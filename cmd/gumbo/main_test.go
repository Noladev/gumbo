package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/record"
)

type stub struct {
	id  string
	ws  []engine.Window
	ran bool
	res *engine.Result // when set, Run answers with it and err
	err error
}

func (s *stub) ID() string                           { return s.id }
func (s *stub) Describe(context.Context) engine.Info { return engine.Info{ID: s.id} }
func (s *stub) Run(context.Context, engine.Request) (*engine.Result, error) {
	s.ran = true
	if s.res != nil {
		return s.res, s.err
	}
	return nil, fmt.Errorf("stub doesn't run")
}
func (s *stub) Budget(context.Context) ([]engine.Window, error) { return s.ws, nil }

func low() []engine.Window {
	return []engine.Window{{Pool: "Gemini Models", Window: "5h", RemainingPct: 5, ResetsAt: time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)}}
}

// SPEC-gumbo-ledger SCN-001, SCN-005. Covers REQ-BUD-001, REQ-BUD-002, REQ-BUD-009.
func TestPrintBudget(t *testing.T) {
	engs := map[string]engine.Engine{
		"claude-code": &stub{id: "claude-code"},
		"antigravity": &stub{id: "antigravity", ws: []engine.Window{{Pool: "Gemini Models", Window: "5h", RemainingPct: 40, ResetsAt: time.Now().Add(time.Hour)}}},
		"saved":       &stub{id: "saved", ws: []engine.Window{{Pool: "Claude", Window: "5h", RemainingPct: 70, ResetsAt: time.Now().Add(time.Hour), AsOf: time.Now()}}},
	}
	var out bytes.Buffer
	printBudget(&out, []string{"claude-code", "antigravity", "saved"}, func(id string) (engine.Engine, error) { return engs[id], nil })
	for _, want := range []string{"claude-code  unknown", "antigravity  Gemini Models", "5h", "40.0% left, resets ", "70.0% left", ", as of "} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
}

// SPEC-gumbo-ledger SCN-002. Covers REQ-BUD-004.
func TestLagniappeGuardExitsTwo(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(spec, []byte("a spec"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &stub{id: "antigravity", ws: low()}
	getEngine = func(string) (engine.Engine, error) { return s, nil }
	t.Cleanup(func() { getEngine = engine.Get })

	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--min-remaining", "10", "--runs", filepath.Join(dir, "runs")}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || s.ran || !strings.Contains(out.String(), "NOT STARTED: Gemini Models 5h window has 5% left") {
		t.Fatalf("code %d, ran %v, output:\n%s", code, s.ran, out.String())
	}
	if _, err := runLagniappe([]string{"--engine", "x", "--spec", spec, "--min-remaining", "150"}, &out); err == nil {
		t.Fatal("--min-remaining 150 was accepted")
	}
}

// SPEC-gumbo-lagniappe-no-verdict SCN-001. Covers REQ-NOV-001, REQ-NOV-002, REQ-NOV-003, REQ-NOV-004.
func TestLagniappeNoVerdictExitsThree(t *testing.T) {
	dir := t.TempDir()
	spec, diff, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff"), filepath.Join(dir, "runs")
	for file, text := range map[string]string{spec: "a spec", diff: "+a line"} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The engine finished, and even answered with an approval, but was denied an action.
	s := &stub{id: "antigravity", res: &engine.Result{
		Structured: json.RawMessage(`{"decision":"approve","reasons":[],"notes":[]}`), Denied: []string{"command"},
	}, err: fmt.Errorf("%w: command", engine.ErrDenied)}
	getEngine = func(string) (engine.Engine, error) { return s, nil }
	t.Cleanup(func() { getEngine = engine.Get })

	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--runs", runs}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if code != 3 || !s.ran {
		t.Fatalf("code %d, ran %v, output:\n%s", code, s.ran, out.String())
	}
	var line string
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.Contains(l, "NO VERDICT") {
			line = l
		}
	}
	if !strings.Contains(line, "(antigravity, diff-review): NO VERDICT: ") || !strings.Contains(line, "command") {
		t.Fatalf("no NO VERDICT line naming the denied action:\n%s", out.String())
	}
	if strings.Contains(out.String(), "VETO") || strings.Contains(out.String(), "APPROVE") {
		t.Fatalf("output reads as a veto or an approval:\n%s", out.String())
	}

	files, err := filepath.Glob(filepath.Join(runs, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("run records: %v, err %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	rec, err := record.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Verdict != nil || rec.Result.Status == "ok" || rec.Result.Status == "vetoed" || !strings.Contains(rec.Result.Summary, "command") {
		t.Fatalf("run record: verdict %+v, result %+v", rec.Verdict, rec.Result)
	}
}

// SPEC-gumbo-ci-ignore SCN-003: `gumbo intake --ci-ignore` reaches the configuration every
// dispatch is made from. Covers REQ-CIG-004.
func TestIntakeTakesCIIgnore(t *testing.T) {
	getEngine = func(id string) (engine.Engine, error) { return &stub{id: id}, nil }
	t.Cleanup(func() { getEngine = engine.Get })

	var out bytes.Buffer
	c, err := intakeConfig([]string{"--author", "claude-code", "--judge", "antigravity", "--ci-ignore", "CodeRabbit,lint bot"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Template.CIIgnore; len(got) != 2 || got[0] != "CodeRabbit" || got[1] != "lint bot" {
		t.Fatalf("CIIgnore: %q", got)
	}
	c, err = intakeConfig([]string{"--author", "claude-code", "--judge", "antigravity"}, &out)
	if err != nil || len(c.Template.CIIgnore) != 0 {
		t.Fatalf("without --ci-ignore: %q, err %v", c.Template.CIIgnore, err)
	}
}

// SPEC-gumbo-check-hook SCN-004. Covers REQ-HKC-006.
func TestHookPassesArgsAndNeverFails(t *testing.T) {
	cwd := t.TempDir()
	payload := `{"hook_event_name":"PostToolUse","tool_name":"Write","cwd":` + jsonString(cwd) +
		`,"tool_input":{"file_path":` + jsonString(filepath.Join(cwd, "specs", "a.md")) + `}}`
	var out bytes.Buffer
	err := runHook([]string{"check-after-edit", "--host", "claude-code", "--paths", "specs", "--", "gumbo-no-such-command-x"}, strings.NewReader(payload), &out)
	if err != nil || out.Len() != 0 {
		t.Fatalf("err %v, out %q", err, out.String())
	}
	// A guard given bad arguments still answers, with nothing to report.
	err = runHook([]string{"check-after-edit", "--host=claude-code"}, strings.NewReader(payload), &out)
	if err != nil || out.Len() != 0 {
		t.Fatalf("bad args: err %v, out %q", err, out.String())
	}
	if err := runHook([]string{"no-verify", "--paths", "x"}, strings.NewReader(payload), &out); err == nil {
		t.Fatal("no-verify accepted arguments")
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
