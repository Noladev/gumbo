package lagniappe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
)

// fake is an engine that returns a canned answer, and canned budgets in order.
type fake struct {
	res     *engine.Result
	err     error
	got     engine.Request
	ran     bool
	budgets [][]engine.Window
}

func (f *fake) ID() string                           { return "fake" }
func (f *fake) Describe(context.Context) engine.Info { return engine.Info{ID: "fake"} }
func (f *fake) Run(_ context.Context, req engine.Request) (*engine.Result, error) {
	f.got, f.ran = req, true
	return f.res, f.err
}
func (f *fake) Budget(context.Context) ([]engine.Window, error) {
	if len(f.budgets) == 0 {
		return nil, nil
	}
	b := f.budgets[0]
	if len(f.budgets) > 1 {
		f.budgets = f.budgets[1:]
	}
	return b, nil
}

func window(pct float64) []engine.Window {
	return []engine.Window{{Pool: "Gemini Models", Window: "5h", RemainingPct: pct,
		ResetsAt: time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)}}
}

// SPEC-gumbo-ledger SCN-003. Covers REQ-BUD-003.
func TestRunRecordsBudgetBeforeAndAfter(t *testing.T) {
	f := &fake{res: structured(`{"decision":"approve","reasons":[],"notes":[]}`), budgets: [][]engine.Window{window(80), window(75)}}
	out := judge(t, f, engine.Info{})
	b := out.Record.Budget
	if b == nil || len(b.Before) != 1 || len(b.After) != 1 || *b.Before[0].RemainingPct != 80 || *b.After[0].RemainingPct != 75 {
		t.Fatalf("budget = %+v, want 80 before and 75 after", b)
	}
	if b.Before[0].ResetsAt == nil {
		t.Fatal("reset time not recorded")
	}
}

// SPEC-gumbo-ledger SCN-002. Covers REQ-BUD-004, REQ-BUD-005.
func TestBudgetGuard(t *testing.T) {
	f := &fake{res: structured(`{"decision":"approve","reasons":[],"notes":[]}`), budgets: [][]engine.Window{window(5)}}
	out := Judge(context.Background(), f, engine.Info{}, Input{SpecPath: "s.md", Spec: "x", MinRemaining: 10})
	if f.ran {
		t.Fatal("the engine ran despite the guard")
	}
	if !strings.Contains(out.Blocked, "Gemini Models 5h window has 5% left") || out.Record.Result.Status != "skipped" {
		t.Fatalf("blocked = %q, status = %q", out.Blocked, out.Record.Result.Status)
	}
	if err := out.Record.Validate(); err != nil {
		t.Fatalf("skipped run record is invalid: %v", err)
	}

	f = &fake{res: structured(`{"decision":"approve","reasons":[],"notes":[]}`)} // budget unknown
	out = Judge(context.Background(), f, engine.Info{}, Input{SpecPath: "s.md", Spec: "x", MinRemaining: 10})
	if !f.ran || !out.Approved || len(out.Notices) != 1 || !strings.Contains(out.Notices[0], "couldn't check the budget") {
		t.Fatalf("unknown budget: ran=%v approved=%v notices=%q", f.ran, out.Approved, out.Notices)
	}
}

func judge(t *testing.T, f *fake, info engine.Info) Outcome {
	t.Helper()
	out := Judge(context.Background(), f, info, Input{SpecPath: "specs/x.md", Spec: "spec text"})
	if err := out.Record.Validate(); err != nil {
		t.Fatalf("run record is invalid: %v", err)
	}
	return out
}

func structured(s string) *engine.Result {
	return &engine.Result{Structured: json.RawMessage(s), Turns: 1, Duration: time.Second}
}

func TestApproveAndVeto(t *testing.T) {
	f := &fake{res: structured(`{"decision":"approve","reasons":[]}`)}
	out := judge(t, f, engine.Info{})
	if !out.Approved || out.Record.Result.Status != "ok" || out.Record.Action != "spec-review" {
		t.Fatalf("approve: %+v %+v", out, out.Record.Result)
	}
	if f.got.Mode != engine.ReadOnly || !strings.Contains(f.got.Prompt, "spec text") || string(f.got.Schema) != Schema {
		t.Fatalf("request: %+v", f.got)
	}

	out = judge(t, &fake{res: structured(`{"decision":"veto","reasons":["requirement A: vague"]}`)}, engine.Info{})
	if out.Approved || out.Record.Result.Status != "vetoed" || out.Reasons[0] != "requirement A: vague" {
		t.Fatalf("veto: %+v", out)
	}
}

func TestFailsClosed(t *testing.T) {
	cases := map[string]*fake{
		"no answer":       {res: &engine.Result{}},
		"prose":           {res: &engine.Result{Text: "Looks good to me!"}},
		"unknown verdict": {res: structured(`{"decision":"maybe","reasons":[]}`)},
		"bare veto":       {res: structured(`{"decision":"veto","reasons":[]}`)},
		"approve+reasons": {res: structured(`{"decision":"approve","reasons":["requirement A: vague"]}`)},
		"extra field":     {res: structured(`{"decision":"approve","reasons":[],"score":5}`)},
		"engine error":    {err: errors.New("boom")},
		"denied":          {res: structured(`{"decision":"approve","reasons":[]}`), err: fmt.Errorf("%w: command", engine.ErrDenied)},
	}
	for name, f := range cases {
		if out := judge(t, f, engine.Info{}); out.Approved {
			t.Errorf("%s: approved, want veto", name)
		}
	}
	if out := judge(t, &fake{}, engine.Info{Problem: "login expired"}); out.Approved || out.Record.Result.Status != "error" {
		t.Errorf("engine problem: %+v", out)
	}
}

func TestTextVerdictAccepted(t *testing.T) {
	out := judge(t, &fake{res: &engine.Result{Text: ` {"decision":"approve","reasons":[],"notes":["consider X"]} `}}, engine.Info{})
	if !out.Approved || len(out.Notes) != 1 || out.Record.Result.Summary != "approved; 1 notes" {
		t.Fatalf("a valid verdict in the text answer was rejected: %+v", out)
	}
}

func TestDiffPrompt(t *testing.T) {
	p := Prompt(Input{SpecPath: "s.md", Spec: "S", Diff: "+added"})
	if !strings.Contains(p, "code change") || !strings.Contains(p, "<diff>\n+added") {
		t.Fatalf("diff prompt: %s", p)
	}
}

func TestNewIDSortsByTime(t *testing.T) {
	a, b := NewID(time.UnixMilli(1_000_000)), NewID(time.UnixMilli(2_000_000))
	if len(a) != len(b) || a >= b {
		t.Fatalf("ids %q, %q don't sort by time", a, b)
	}
}
