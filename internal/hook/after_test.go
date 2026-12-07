package hook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess is not a test: the guard runs this test binary as its check command.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("GUMBO_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "fail":
		fmt.Println("specs/a.md:3: 1 problem")
		os.Exit(1)
	case "big":
		fmt.Print(strings.Repeat("x", 10000))
		os.Exit(1)
	case "silent":
		os.Exit(3)
	case "sleep":
		time.Sleep(10 * time.Second)
	case "touch":
		os.WriteFile(os.Getenv("GUMBO_TOUCH"), []byte("ran"), 0o644)
	}
	os.Exit(0)
}

// helper returns guard args that run this test binary in the given mode.
func helper(t *testing.T, mode string, extra ...string) []string {
	t.Setenv("GUMBO_HELPER", mode)
	args := append([]string{"--paths", "specs,decisions"}, extra...)
	return append(args, "--", os.Args[0], "-test.run=^TestHelperProcess$")
}

func written(host Host, cwd, file string) *Event {
	ev := &Event{Host: host, Name: "PostToolUse", Kind: Write, Tool: "Write", CWD: cwd, Path: filepath.Join(cwd, file)}
	if host == Antigravity {
		ev.Tool, ev.Result = "write_file", "Created file."
	}
	return ev
}

// after runs the guard and renders its answer the way `gumbo hook` does.
func after(t *testing.T, ev *Event, args []string) (out, stderr string) {
	t.Helper()
	g, _ := Lookup("check-after-edit")
	var errb, outb bytes.Buffer
	report, err := g.After(ev, args, &errb)
	if err != nil {
		t.Fatal(err)
	}
	if err := Respond(&outb, ev, Decision{Report: report}); err != nil {
		t.Fatal(err)
	}
	return outb.String(), errb.String()
}

// SPEC-gumbo-check-hook SCN-001. Covers REQ-HKC-001, REQ-HKC-003, REQ-HKC-007.
func TestCheckAfterEditReportsToClaude(t *testing.T) {
	cwd := t.TempDir()
	out, _ := after(t, written(ClaudeCode, cwd, "specs/a.md"), helper(t, "fail"))
	var got struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Decision != "block" || !strings.Contains(got.Reason, "1 problem") {
		t.Fatalf("got %q", out)
	}
	// A relative path and nested directory count too.
	ev := written(ClaudeCode, cwd, "")
	ev.Path = filepath.Join("decisions", "x", "D-0001.md")
	if out, _ := after(t, ev, helper(t, "fail")); !strings.Contains(out, "1 problem") {
		t.Fatalf("nested relative path not checked: %q", out)
	}
	// It runs in the agent's working directory.
	touch := filepath.Join(cwd, "ran")
	t.Setenv("GUMBO_TOUCH", "ran")
	after(t, written(ClaudeCode, cwd, "specs/a.md"), helper(t, "touch"))
	if _, err := os.Stat(touch); err != nil {
		t.Fatalf("command didn't run in the working directory: %v", err)
	}
}

// SPEC-gumbo-check-hook SCN-002. Covers REQ-HKC-008.
func TestCheckAfterEditReportsToAntigravity(t *testing.T) {
	cwd := t.TempDir()
	out, _ := after(t, written(Antigravity, cwd, "specs/a.md"), helper(t, "fail"))
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 ||
		!strings.HasPrefix(got["overwriteResult"], "Created file.\n\n") || !strings.Contains(got["overwriteResult"], "1 problem") {
		t.Fatalf("got %q", out)
	}
	ev := written(Antigravity, cwd, "specs/a.md")
	ev.Result = ""
	out, _ = after(t, ev, helper(t, "fail"))
	if !strings.Contains(out, `{"overwriteResult":"Gumbo:`) {
		t.Fatalf("empty result: got %q", out)
	}
}

// SPEC-gumbo-check-hook SCN-003. Covers REQ-HKC-002, REQ-HKC-004, REQ-HKC-009.
func TestCheckAfterEditQuiet(t *testing.T) {
	cwd := t.TempDir()
	t.Setenv("GUMBO_TOUCH", "ran")
	for _, ev := range []*Event{
		written(ClaudeCode, cwd, "src/main.go"),
		written(ClaudeCode, cwd, "specsx/a.md"),
		written(ClaudeCode, filepath.Join(cwd, "sub"), "../specs/a.md"),
		{Host: ClaudeCode, Name: "PostToolUse", Kind: Shell, CWD: cwd, Path: filepath.Join(cwd, "specs/a.md")},
	} {
		if out, _ := after(t, ev, helper(t, "touch")); out != "" {
			t.Fatalf("%s: printed %q", ev.Path, out)
		}
	}
	if _, err := os.Stat(filepath.Join(cwd, "ran")); err == nil {
		t.Fatal("the command ran for a file outside --paths")
	}
	if out, _ := after(t, written(ClaudeCode, cwd, "specs/a.md"), helper(t, "pass")); out != "" {
		t.Fatalf("passing check printed %q to Claude Code", out)
	}
	if out, _ := after(t, written(Antigravity, cwd, "specs/a.md"), helper(t, "pass")); strings.TrimSpace(out) != "{}" {
		t.Fatalf("passing check printed %q to Antigravity", out)
	}
}

// SPEC-gumbo-check-hook SCN-004. Covers REQ-HKC-005, REQ-HKC-006.
func TestCheckAfterEditFailsOpen(t *testing.T) {
	cwd := t.TempDir()
	out, stderr := after(t, written(ClaudeCode, cwd, "specs/a.md"), []string{"--paths", "specs", "--", "gumbo-no-such-command-x"})
	if out != "" || !strings.Contains(stderr, "couldn't run") {
		t.Fatalf("missing command: out %q, stderr %q", out, stderr)
	}
	start := time.Now()
	out, stderr = after(t, written(ClaudeCode, cwd, "specs/a.md"), helper(t, "sleep", "--timeout", "300ms"))
	if out != "" || !strings.Contains(stderr, "ran longer than") || time.Since(start) > 5*time.Second {
		t.Fatalf("timeout: out %q, stderr %q, took %s", out, stderr, time.Since(start))
	}
	// Bad arguments are an error for the caller to log, never a report.
	g, _ := Lookup("check-after-edit")
	if r, err := g.After(written(ClaudeCode, cwd, "specs/a.md"), []string{"--paths", "specs"}, &bytes.Buffer{}); err == nil || r != "" {
		t.Fatal("a guard with no command didn't refuse")
	}
}

// SPEC-gumbo-check-hook SCN-005. Covers REQ-HKC-003.
func TestCheckAfterEditCutsLongOutput(t *testing.T) {
	cwd := t.TempDir()
	out, _ := after(t, written(ClaudeCode, cwd, "specs/a.md"), helper(t, "big"))
	var got struct{ Reason string }
	json.Unmarshal([]byte(out), &got)
	_, body, _ := strings.Cut(got.Reason, "\n") // past the header, which names the command
	if strings.Count(body, "x") != MaxReport || !strings.HasSuffix(body, "\n[output cut: 6000 more bytes]") {
		t.Fatalf("body has %d x's: %q", strings.Count(body, "x"), body[len(body)-60:])
	}
	out, _ = after(t, written(ClaudeCode, cwd, "specs/a.md"), helper(t, "silent"))
	if !strings.Contains(out, "exit status 3") || !strings.Contains(out, "printed nothing") {
		t.Fatalf("silent failure: %q", out)
	}
}

// SPEC-gumbo-check-hook SCN-007. Covers REQ-HKC-010.
func TestCheckAfterEditOnlyIf(t *testing.T) {
	cwd := t.TempDir()
	args := helper(t, "fail", "--only-if", "roux.yaml")
	if out, _ := after(t, written(ClaudeCode, cwd, "specs/a.md"), args); out != "" {
		t.Fatalf("ran without roux.yaml: %q", out)
	}
	os.WriteFile(filepath.Join(cwd, "roux.yaml"), nil, 0o644)
	if out, _ := after(t, written(ClaudeCode, cwd, "specs/a.md"), args); !strings.Contains(out, "1 problem") {
		t.Fatalf("didn't run with roux.yaml: %q", out)
	}
}
