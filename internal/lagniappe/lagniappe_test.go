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

// fake is an engine that returns a canned answer.
type fake struct {
	res *engine.Result
	err error
	got engine.Request
}

func (f *fake) ID() string                           { return "fake" }
func (f *fake) Describe(context.Context) engine.Info { return engine.Info{ID: "fake"} }
func (f *fake) Run(_ context.Context, req engine.Request) (*engine.Result, error) {
	f.got = req
	return f.res, f.err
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

	out = judge(t, &fake{res: structured(`{"decision":"veto","reasons":["REQ-A-001: vague"]}`)}, engine.Info{})
	if out.Approved || out.Record.Result.Status != "vetoed" || out.Reasons[0] != "REQ-A-001: vague" {
		t.Fatalf("veto: %+v", out)
	}
}

func TestFailsClosed(t *testing.T) {
	cases := map[string]*fake{
		"no answer":       {res: &engine.Result{}},
		"prose":           {res: &engine.Result{Text: "Looks good to me!"}},
		"unknown verdict": {res: structured(`{"decision":"maybe","reasons":[]}`)},
		"bare veto":       {res: structured(`{"decision":"veto","reasons":[]}`)},
		"approve+reasons": {res: structured(`{"decision":"approve","reasons":["REQ-A-001: vague"]}`)},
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
