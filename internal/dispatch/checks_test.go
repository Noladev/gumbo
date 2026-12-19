package dispatch

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Passes only when run in the repository's top level: the path is relative to the directory.
const topCheck = "git ls-files --error-unmatch specs/a.md"

// Fails on every platform, with a message.
const failCheck = "git gumbo-no-such-command"

func checksCmd(t *testing.T, dir string, run bool) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code, err := Checks(context.Background(), dir, run, false, "", 0, &out)
	if err != nil {
		t.Fatal(err)
	}
	return code, out.String()
}

// SPEC-gumbo-checks SCN-001. Covers REQ-CHK-001, REQ-CHK-002.
func TestChecksList(t *testing.T) {
	dir := repo(t, "# the project's checks\n\n"+topCheck+"\n  git --version\n")
	// From a subdirectory: the checks are the repository's, not the directory's.
	code, out := checksCmd(t, filepath.Join(dir, "specs"), false)
	first, second := strings.Index(out, "  "+topCheck+"\n"), strings.Index(out, "  git --version\n")
	if code != ChecksPass || first < 0 || second < first || strings.Contains(out, "the project's checks") {
		t.Fatalf("code %d, output:\n%s", code, out)
	}
	// The same hash a dispatch of this repository records.
	r := dispatch(t, dir, &fake{id: "a", do: writes("pass.txt")}, &fake{id: "b", verdict: approve}, 0)
	if r.Hash == "" || !strings.Contains(out, r.Hash) {
		t.Fatalf("dispatch locked %q, output:\n%s", r.Hash, out)
	}
	// The working tree as it is, committed or not.
	write(t, filepath.Join(dir, ".gumbo", "checks"), "git --version\n")
	if _, out := checksCmd(t, dir, false); strings.Contains(out, topCheck) || strings.Contains(out, r.Hash) || !strings.Contains(out, Hash([]byte("git --version\n"))) {
		t.Fatalf("after an edit, output:\n%s", out)
	}
}

// SPEC-gumbo-checks SCN-002. Covers REQ-CHK-004, REQ-CHK-005, REQ-CHK-006.
func TestChecksRun(t *testing.T) {
	dir := repo(t, topCheck+"\n"+failCheck+"\n")
	code, out := checksCmd(t, filepath.Join(dir, "specs"), true)
	if code != ChecksFail || !strings.Contains(out, "ok   "+topCheck+" (exit 0, ") ||
		!strings.Contains(out, "FAIL "+failCheck+" (exit 1, ") || !strings.Contains(out, "is not a git command") {
		t.Fatalf("code %d, output:\n%s", code, out)
	}
	if strings.Count(out, "s)\n") != 2 {
		t.Fatalf("want a duration per check:\n%s", out)
	}

	write(t, filepath.Join(dir, ".gumbo", "checks"), topCheck+"\n")
	code, out = checksCmd(t, dir, true)
	if code != ChecksPass || !strings.Contains(out, "ok   "+topCheck+" (exit 0, ") || strings.Contains(out, "FAIL") {
		t.Fatalf("passing only: code %d, output:\n%s", code, out)
	}
}

// SPEC-gumbo-checks SCN-003. Covers REQ-CHK-003.
func TestChecksNone(t *testing.T) {
	for name, checks := range map[string]string{"missing": "-", "only comments": "# nothing yet\n\n# still nothing\n"} {
		dir := repo(t, checks)
		for _, run := range []bool{false, true} {
			if code, out := checksCmd(t, dir, run); code != NoChecks || !strings.Contains(out, "no checks") {
				t.Fatalf("%s (run %v): code %d, output:\n%s", name, run, code, out)
			}
		}
	}
	if _, err := Checks(context.Background(), filepath.Join(os.TempDir(), "gumbo-no-such-dir"), false, false, "", 0, &bytes.Buffer{}); err == nil {
		t.Fatal("a directory outside any repository was accepted")
	}
}
