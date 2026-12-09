package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	got engine.Request
}

func (s *stub) ID() string                           { return s.id }
func (s *stub) Describe(context.Context) engine.Info { return engine.Info{ID: s.id} }
func (s *stub) Run(_ context.Context, req engine.Request) (*engine.Result, error) {
	s.ran, s.got = true, req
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

const fixtureDiff = `diff --git a/app/main.go b/app/main.go
index 1111111..2222222 100644
--- a/app/main.go
+++ b/app/main.go
@@ -1 +1 @@
-old
+main-change
diff --git a/testdata/big.json b/testdata/big.json
index 1111111..2222222 100644
--- a/testdata/big.json
+++ b/testdata/big.json
@@ -1 +1 @@
-old
+json-change
diff --git a/ui/__snapshots__/a.snap b/ui/__snapshots__/a.snap
index 1111111..2222222 100644
--- a/ui/__snapshots__/a.snap
+++ b/ui/__snapshots__/a.snap
@@ -1 +1 @@
-old
+snap-change
`

// lagniappeWith runs `gumbo lagniappe` with a stub engine, a spec and the given extra arguments,
// and returns its exit code, output and the one run record it wrote.
func lagniappeWith(t *testing.T, s *stub, args ...string) (int, string, *record.Record) {
	t.Helper()
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(spec, []byte("a spec"), 0o644); err != nil {
		t.Fatal(err)
	}
	getEngine = func(string) (engine.Engine, error) { return s, nil }
	t.Cleanup(func() { getEngine = engine.Get })

	var out bytes.Buffer
	runs := filepath.Join(dir, "runs")
	code, err := runLagniappe(append([]string{"--engine", "antigravity", "--spec", spec, "--runs", runs}, args...), &out)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(runs, "*.json"))
	if len(files) != 1 {
		t.Fatalf("want one run record, got %d", len(files))
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	rec, err := record.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return code, out.String(), rec
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-001, with the diff from --diff.
// Covers REQ-EXC-001, REQ-EXC-002, REQ-EXC-003, REQ-EXC-005.
func TestLagniappeExcludeFromDiffFile(t *testing.T) {
	diff := filepath.Join(t.TempDir(), "change.diff")
	writeFile(t, diff, fixtureDiff)
	s := &stub{id: "antigravity"}
	_, _, rec := lagniappeWith(t, s, "--diff", diff, "--exclude", "testdata/", "--exclude", "*.snap")
	if !s.ran || !strings.Contains(s.got.Prompt, "main-change") {
		t.Fatalf("ran %v, prompt:\n%s", s.ran, s.got.Prompt)
	}
	for _, gone := range []string{"json-change", "snap-change", "testdata/big.json", "a.snap"} {
		if strings.Contains(s.got.Prompt, gone) {
			t.Fatalf("the judge's diff still has %q:\n%s", gone, s.got.Prompt)
		}
	}
	if want := []string{"testdata/big.json", "ui/__snapshots__/a.snap"}; !slices.Equal(rec.Subject.Excluded, want) {
		t.Fatalf("record lists %q, want %q", rec.Subject.Excluded, want)
	}

	var out bytes.Buffer
	if _, err := runLagniappe([]string{"--engine", "x", "--spec", diff, "--diff", diff, "--exclude", "[a"}, &out); err == nil {
		t.Fatal("a malformed --exclude glob was accepted")
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-001 and SCN-002, with the diff from --base.
// Covers REQ-EXC-001, REQ-EXC-002, REQ-EXC-004, REQ-EXC-005.
func TestLagniappeExcludeFromBase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com",
			"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	fixture := strings.Repeat("a line of fixture data\n", 20)
	writeFile(t, filepath.Join(repo, "app", "main.go"), "package main\n")
	writeFile(t, filepath.Join(repo, "testdata", "old.json"), fixture)
	writeFile(t, filepath.Join(repo, "ui", "__snapshots__", "a.snap"), "snap\n")
	git("init", "-q")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("branch", "start")
	writeFile(t, filepath.Join(repo, "app", "main.go"), "package main\n\n// main-change\n")
	writeFile(t, filepath.Join(repo, "ui", "__snapshots__", "a.snap"), "snap-change\n")
	writeFile(t, filepath.Join(repo, "data", "new.json"), fixture)
	if err := os.Remove(filepath.Join(repo, "testdata", "old.json")); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "change")
	t.Chdir(repo)

	s := &stub{id: "antigravity"}
	_, _, rec := lagniappeWith(t, s, "--base", "start", "--exclude", "testdata/", "--exclude", "*.snap")
	if !s.ran || !strings.Contains(s.got.Prompt, "main-change") {
		t.Fatalf("ran %v, prompt:\n%s", s.ran, s.got.Prompt)
	}
	for _, gone := range []string{"snap-change", "new.json", "old.json"} {
		if strings.Contains(s.got.Prompt, gone) {
			t.Fatalf("the judge's diff still has %q:\n%s", gone, s.got.Prompt)
		}
	}
	if want := []string{"data/new.json", "ui/__snapshots__/a.snap"}; !slices.Equal(rec.Subject.Excluded, want) {
		t.Fatalf("record lists %q, want %q", rec.Subject.Excluded, want)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-003. Covers REQ-EXC-006.
func TestLagniappeExcludeNothingLeftExitsTwo(t *testing.T) {
	diff := filepath.Join(t.TempDir(), "change.diff")
	writeFile(t, diff, "diff --git a/testdata/big.json b/testdata/big.json\nindex 1111111..2222222 100644\n"+
		"--- a/testdata/big.json\n+++ b/testdata/big.json\n@@ -1 +1 @@\n-old\n+json-change\n")
	s := &stub{id: "antigravity"}
	code, out, rec := lagniappeWith(t, s, "--diff", diff, "--exclude", "testdata/")
	if code != 2 || s.ran || !strings.Contains(out, "nothing was left to judge") {
		t.Fatalf("code %d, ran %v, output:\n%s", code, s.ran, out)
	}
	if rec.Result.Status != "skipped" || rec.Verdict != nil || !slices.Equal(rec.Subject.Excluded, []string{"testdata/big.json"}) {
		t.Fatalf("record: %+v, verdict %v, excluded %q", rec.Result, rec.Verdict, rec.Subject.Excluded)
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
