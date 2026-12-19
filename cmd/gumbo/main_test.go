package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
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
	got engine.Request
}

func (s *stub) ID() string                           { return s.id }
func (s *stub) Describe(context.Context) engine.Info { return engine.Info{ID: s.id} }
func (s *stub) Run(_ context.Context, req engine.Request) (*engine.Result, error) {
	s.ran, s.got = true, req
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

func fileDiff(path string) string {
	return "diff --git a/" + path + " b/" + path + "\nindex 1111111..2222222 100644\n--- a/" + path + "\n+++ b/" + path +
		"\n@@ -1 +1 @@\n-old " + path + "\n+new " + path + "\n"
}

// lagniappeRecord reads the one run record in dir.
func lagniappeRecord(t *testing.T, dir string) *record.Record {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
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
	return rec
}

func approvingStub(t *testing.T) *stub {
	t.Helper()
	s := &stub{id: "antigravity", res: &engine.Result{Structured: json.RawMessage(`{"decision":"approve","reasons":[],"notes":[]}`)}}
	getEngine = func(string) (engine.Engine, error) { return s, nil }
	t.Cleanup(func() { getEngine = engine.Get })
	return s
}

// SPEC-gumbo-lagniappe-exclude SCN-001, with the diff from --diff.
// Covers REQ-EXC-001, REQ-EXC-002, REQ-EXC-003, REQ-EXC-005.
func TestLagniappeExcludeFromDiffFile(t *testing.T) {
	dir := t.TempDir()
	spec, diff, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff"), filepath.Join(dir, "runs")
	text := fileDiff("app/main.go") + fileDiff("testdata/big.json") + fileDiff("ui/__snapshots__/a.snap")
	for file, text := range map[string]string{spec: "a spec", diff: text} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)

	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--runs", runs,
		"--exclude", "testdata/", "--exclude", "*.snap"}, &out)
	if err != nil || code != 0 || !s.ran {
		t.Fatalf("code %d, err %v, ran %v, output:\n%s", code, err, s.ran, out.String())
	}
	if p := s.got.Prompt; !strings.Contains(p, "new app/main.go") || strings.Contains(p, "big.json") || strings.Contains(p, "a.snap") {
		t.Fatalf("the judge's diff isn't just app/main.go:\n%s", p)
	}
	rec := lagniappeRecord(t, runs)
	if got := rec.Subject.Excluded; len(got) != 2 || got[0] != "testdata/big.json" || got[1] != "ui/__snapshots__/a.snap" {
		t.Fatalf("record lists %q", got)
	}

	// --exclude filters a diff, so it needs one; and a glob must be well formed.
	if _, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--exclude", "testdata/"}, &out); err == nil {
		t.Fatal("--exclude without --diff or --base was accepted")
	}
	if _, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--exclude", "[a"}, &out); err == nil {
		t.Fatal("a malformed glob was accepted")
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-002, with the diff from --base.
// Covers REQ-EXC-001, REQ-EXC-004, REQ-EXC-005.
func TestLagniappeExcludeFromBase(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(path, text string) {
		t.Helper()
		file := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	write("spec.md", "a spec\n")
	write("app/main.go", "package main\n")
	write("testdata/old.json", `{"fixture": "a line long enough for git to see the rename"}`+"\n")
	git("add", "-A")
	git("commit", "-q", "-m", "init")
	git("checkout", "-q", "-b", "change")
	write("app/main.go", "package main\n\nfunc main() {}\n")
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	git("mv", "testdata/old.json", "data/new.json")
	git("add", "-A")
	git("commit", "-q", "-m", "change")
	t.Chdir(dir)
	s := approvingStub(t)

	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", "spec.md", "--base", "main", "--runs", "runs",
		"--exclude", "testdata/"}, &out)
	if err != nil || code != 0 || !s.ran {
		t.Fatalf("code %d, err %v, ran %v, output:\n%s", code, err, s.ran, out.String())
	}
	if p := s.got.Prompt; !strings.Contains(p, "+func main() {}") || strings.Contains(p, "new.json") || strings.Contains(p, "old.json") {
		t.Fatalf("the judge's diff isn't just app/main.go:\n%s", p)
	}
	rec := lagniappeRecord(t, "runs")
	if got := rec.Subject.Excluded; len(got) != 1 || got[0] != "data/new.json" {
		t.Fatalf("record lists %q, want the renamed file's new path", got)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-003. Covers REQ-EXC-006.
func TestLagniappeExcludeEverythingExitsTwo(t *testing.T) {
	dir := t.TempDir()
	spec, diff, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff"), filepath.Join(dir, "runs")
	for file, text := range map[string]string{spec: "a spec", diff: fileDiff("testdata/big.json")} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)

	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--runs", runs, "--exclude", "testdata/"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || s.ran || !strings.Contains(out.String(), "nothing left to judge") {
		t.Fatalf("code %d, ran %v, output:\n%s", code, s.ran, out.String())
	}
	rec := lagniappeRecord(t, runs)
	if rec.Result.Status != "skipped" || rec.Verdict != nil || len(rec.Subject.Excluded) != 1 || rec.Subject.Excluded[0] != "testdata/big.json" {
		t.Fatalf("run record: result %+v, verdict %+v, subject %+v", rec.Result, rec.Verdict, rec.Subject)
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

// --real-home reaches every dispatch intake makes, and gumbo checks and gumbo dispatch take it.
// Covers REQ-CEN-005.
func TestRealHomeFlag(t *testing.T) {
	getEngine = func(id string) (engine.Engine, error) { return &stub{id: id}, nil }
	t.Cleanup(func() { getEngine = engine.Get })

	var out bytes.Buffer
	c, err := intakeConfig([]string{"--author", "claude-code", "--judge", "antigravity", "--real-home"}, &out)
	if err != nil || !c.Template.RealHome {
		t.Fatalf("with --real-home: %+v, err %v", c.Template.RealHome, err)
	}
	c, err = intakeConfig([]string{"--author", "claude-code", "--judge", "antigravity"}, &out)
	if err != nil || c.Template.RealHome {
		t.Fatalf("without --real-home: %+v, err %v", c.Template.RealHome, err)
	}
	if _, err := runChecks([]string{"--real-home"}, &out); err != nil {
		t.Fatalf("checks --real-home: %v", err)
	}
	if _, err := runDispatch([]string{"--real-home"}, &out); err == nil || strings.Contains(err.Error(), "flag provided but not defined") {
		t.Fatalf("dispatch --real-home: %v", err)
	}
}

// SPEC-gumbo-check-hook SCN-004. Covers REQ-HKC-006.
func TestHookPassesArgsAndNeverFails(t *testing.T) {
	cwd := t.TempDir()
	payload := `{"hook_event_name":"PostToolUse","tool_name":"Write","cwd":` + jsonString(cwd) +
		`,"tool_input":{"file_path":` + jsonString(filepath.Join(cwd, "specs", "a.md")) + `}}`
	var out bytes.Buffer
	code, err := runHook([]string{"check-after-edit", "--host", "claude-code", "--paths", "specs", "--", "gumbo-no-such-command-x"}, strings.NewReader(payload), &out, io.Discard)
	if err != nil || code != 0 || out.Len() != 0 {
		t.Fatalf("err %v, code %d, out %q", err, code, out.String())
	}
	// A guard given bad arguments still answers, with nothing to report.
	code, err = runHook([]string{"check-after-edit", "--host=claude-code"}, strings.NewReader(payload), &out, io.Discard)
	if err != nil || code != 0 || out.Len() != 0 {
		t.Fatalf("bad args: err %v, code %d, out %q", err, code, out.String())
	}
	// An after-tool guard still fails open on input it can't parse.
	code, err = runHook([]string{"check-after-edit", "--host=claude-code"}, strings.NewReader("{not json"), &out, io.Discard)
	if err != nil || code != 0 || out.Len() != 0 {
		t.Fatalf("bad input: err %v, code %d, out %q", err, code, out.String())
	}
	if _, err := runHook([]string{"no-verify", "--paths", "x"}, strings.NewReader(payload), &out, io.Discard); err == nil {
		t.Fatal("no-verify accepted arguments")
	}
}

// SPEC-gumbo-dispatch-guards SCN-003: a before-tool guard that can't decide blocks the call.
// covers REQ-GRD-003
func TestHookFailsClosed(t *testing.T) {
	bad := "{not json"
	var out, errOut bytes.Buffer
	code, err := runHook([]string{"no-verify", "--host", "claude-code"}, strings.NewReader(bad), &out, &errOut)
	if err != nil || code != 2 || out.Len() != 0 {
		t.Fatalf("claude-code: code %d, err %v, out %q", code, err, out.String())
	}
	if !strings.Contains(errOut.String(), "invalid character") {
		t.Fatalf("claude-code: stderr doesn't name the error: %q", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code, err = runHook([]string{"no-verify", "--host", "antigravity"}, strings.NewReader(bad), &out, &errOut)
	if err != nil || code != 0 {
		t.Fatalf("antigravity: code %d, err %v", code, err)
	}
	var got struct{ Decision, Reason string }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("antigravity: output %q: %v", out.String(), err)
	}
	if got.Decision != "deny" || !strings.Contains(got.Reason, "invalid character") {
		t.Fatalf("antigravity: %+v", got)
	}

	// A host Gumbo can't tell blocks too, and so does input it can't read.
	out.Reset()
	if code, _ := runHook([]string{"no-verify"}, strings.NewReader(`{"x":1}`), &out, io.Discard); code != 2 || out.Len() != 0 {
		t.Fatalf("unknown host: code %d, out %q", code, out.String())
	}
	errOut.Reset()
	if code, _ := runHook([]string{"no-verify", "--host", "claude-code"}, iotest.ErrReader(errors.New("pipe broke")), &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "pipe broke") {
		t.Fatalf("unreadable input: code %d, stderr %q", code, errOut.String())
	}
	// A deny it can't answer (outside PreToolUse) blocks as well.
	skip := "--no-" + "verify"
	payload := `{"hookEventName":"PostToolUse","toolCall":{"name":"run_command","args":{"CommandLine":"git commit ` + skip + `"}}}`
	out.Reset()
	if code, _ := runHook([]string{"no-verify", "--host", "antigravity"}, strings.NewReader(payload), &out, io.Discard); code != 0 || !strings.Contains(out.String(), `"deny"`) {
		t.Fatalf("unanswerable: code %d, out %q", code, out.String())
	}

	// A guard with no objection still answers as before.
	ok := `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"git status"}}`
	out.Reset()
	if code, err := runHook([]string{"no-verify", "--host", "claude-code"}, strings.NewReader(ok), &out, io.Discard); err != nil || code != 0 || out.Len() != 0 {
		t.Fatalf("no objection: code %d, err %v, out %q", code, err, out.String())
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// SPEC-gumbo-lagniappe-task SCN-001. Covers REQ-LGT-001, REQ-LGT-004.
func TestLagniappeTaskByID(t *testing.T) {
	dir := t.TempDir()
	spec, diff, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff"), filepath.Join(dir, "runs")
	text := "# A spec\n\n## Tasks\n\n- [ ] **TASK-1**: Import the file. Covers: REQ-1\n- [ ] **TASK-2**: Export the file. Covers: REQ-2\n"
	for file, body := range map[string]string{spec: text, diff: "+a line"} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)
	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--task", "TASK-1", "--runs", runs}, &out)
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v, output:\n%s", code, err, out.String())
	}
	line := "- [ ] **TASK-1**: Import the file. Covers: REQ-1"
	if !strings.Contains(s.got.Prompt, "<task>\n"+line+"\n</task>") {
		t.Fatalf("the prompt doesn't give TASK-1's line as the task:\n%s", s.got.Prompt)
	}
	if rec := lagniappeRecord(t, runs); rec.Subject.Task != line {
		t.Fatalf("run record task %q, want %q", rec.Subject.Task, line)
	}
}

// SPEC-gumbo-lagniappe-task SCN-002. Covers REQ-LGT-002.
func TestLagniappeTaskByHeading(t *testing.T) {
	dir := t.TempDir()
	spec, diff := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff")
	text := "# Plan\n\n### Milestone 1: Import\n\nRead CSV files.\n\n### Milestone 2: Export\n\nWrite JSON files.\n\n## Notes\n\nNothing more.\n"
	for file, body := range map[string]string{spec: text, diff: "+a line"} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)
	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--task", "Milestone 2", "--runs", filepath.Join(dir, "runs")}, &out)
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v, output:\n%s", code, err, out.String())
	}
	if !strings.Contains(s.got.Prompt, "<task>\n### Milestone 2: Export\n\nWrite JSON files.\n</task>") {
		t.Fatalf("the prompt doesn't give the Milestone 2 section as the task:\n%s", s.got.Prompt)
	}
	task := s.got.Prompt[strings.Index(s.got.Prompt, "<task>"):strings.Index(s.got.Prompt, "</task>")]
	if strings.Contains(task, "Milestone 1") || strings.Contains(task, "Nothing more") {
		t.Fatalf("the task holds more than the Milestone 2 section:\n%s", task)
	}
}

// SPEC-gumbo-lagniappe-task SCN-003. Covers REQ-LGT-003, REQ-LGT-005.
func TestLagniappeTaskNotFound(t *testing.T) {
	dir := t.TempDir()
	spec, diff, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff"), filepath.Join(dir, "runs")
	text := "# Plan\n\n### Milestone 1: Import\n\nRead CSV files.\n\n## Tasks\n\n- [ ] **TASK-1**: Import.\n"
	for file, body := range map[string]string{spec: text, diff: "+a line"} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)
	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--task", "Milestone 9", "--runs", runs}, &out)
	if err != nil || code != 2 || !strings.Contains(out.String(), `"Milestone 9" wasn't found`) {
		t.Fatalf("code %d, err %v, output:\n%s", code, err, out.String())
	}
	if _, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--task", "TASK-1", "--runs", runs}, &out); err == nil || !strings.Contains(err.Error(), "--task") {
		t.Fatalf("--task without a diff wasn't a usage error: %v", err)
	}
	if s.ran {
		t.Fatal("the judge ran")
	}
}

// SPEC-gumbo-lagniappe-rulings SCN-001. Covers REQ-RUL-001, REQ-RUL-002, REQ-RUL-005.
func TestLagniappeRulingsInPromptAndRecord(t *testing.T) {
	dir := t.TempDir()
	spec, diff, rulings, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "change.diff"), filepath.Join(dir, "rulings.md"), filepath.Join(dir, "runs")
	ruling := "The owner approved an export button.\n"
	for file, body := range map[string]string{spec: "SPEC TEXT", diff: "+an export button", rulings: ruling} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)
	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--rulings", rulings, "--runs", runs}, &out)
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v, output:\n%s", code, err, out.String())
	}
	p := s.got.Prompt
	block := "<rulings path=" + jsonString(filepath.ToSlash(rulings)) + ">\nThe owner approved an export button.\n</rulings>"
	i, j := strings.Index(p, "</spec>"), strings.Index(p, block)
	if i < 0 || j < i {
		t.Fatalf("the rulings aren't after the spec:\n%s", p)
	}
	for _, want := range []string{"made after the spec", "Where a ruling and the spec disagree, the ruling wins", "a change a ruling allows is not scope creep"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "later one wins") {
		t.Fatalf("one rulings file, yet the prompt orders files:\n%s", p)
	}
	rec := lagniappeRecord(t, runs)
	sum := sha256Hex(ruling)
	if len(rec.Subject.Rulings) != 1 || rec.Subject.Rulings[0].Path != filepath.ToSlash(rulings) || rec.Subject.Rulings[0].SHA256 != sum {
		t.Fatalf("run record rulings %+v, want %s with %s", rec.Subject.Rulings, rulings, sum)
	}

	// Without --rulings, nothing about rulings.
	if _, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--diff", diff, "--runs", filepath.Join(dir, "runs2")}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.got.Prompt, "<rulings") || strings.Contains(s.got.Prompt, "the ruling wins") {
		t.Fatalf("a prompt without --rulings mentions rulings:\n%s", s.got.Prompt)
	}
}

// SPEC-gumbo-lagniappe-rulings SCN-002. Covers REQ-RUL-003, REQ-RUL-004, REQ-RUL-006.
func TestLagniappeRulingsOrderAndMissing(t *testing.T) {
	dir := t.TempDir()
	spec, a, b, runs := filepath.Join(dir, "spec.md"), filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md"), filepath.Join(dir, "runs")
	for file, body := range map[string]string{spec: "a spec", a: "RULING A", b: "RULING B"} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := approvingStub(t)
	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--rulings", a, "--rulings", b, "--runs", runs}, &out)
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v, output:\n%s", code, err, out.String())
	}
	p := s.got.Prompt
	if ia, ib := strings.Index(p, "RULING A"), strings.Index(p, "RULING B"); ia < 0 || ib < ia {
		t.Fatalf("a.md isn't before b.md:\n%s", p)
	}
	if !strings.Contains(p, "Where two rulings files disagree, the later one wins") {
		t.Fatalf("the prompt doesn't say the later file wins:\n%s", p)
	}
	if rec := lagniappeRecord(t, runs); len(rec.Subject.Rulings) != 2 || rec.Subject.Rulings[0].Path != filepath.ToSlash(a) || rec.Subject.Rulings[1].Path != filepath.ToSlash(b) {
		t.Fatalf("run record rulings %+v", rec.Subject.Rulings)
	}

	s.ran = false
	out.Reset()
	missing := filepath.Join(dir, "missing.md")
	code, err = runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--rulings", a, "--rulings", missing, "--runs", filepath.Join(dir, "runs2")}, &out)
	if err != nil || code != 2 || !strings.Contains(out.String(), "missing.md") || !strings.Contains(out.String(), "NOT STARTED") {
		t.Fatalf("code %d, err %v, output:\n%s", code, err, out.String())
	}
	if s.ran {
		t.Fatal("the judge ran")
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
