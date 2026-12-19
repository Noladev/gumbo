package dispatch

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// SPEC-gumbo-check-quotes SCN-002. Covers REQ-QOT-001, REQ-QOT-002.
func TestPlainCheckLinesUnchanged(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go isn't installed")
	}
	want, err := exec.Command("go", "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, c := range []struct{ line, want string }{
		{"go version", strings.TrimSpace(string(want))},
		{"echo plain", "plain"},
	} {
		res, out := runCheck(context.Background(), dir, c.line, time.Minute, false)
		if res.ExitCode != 0 {
			t.Errorf("%s: exit %d: %s", c.line, res.ExitCode, out)
		}
		if res.Command != c.line {
			t.Errorf("%s: recorded command %q", c.line, res.Command)
		}
		if out != c.want {
			t.Errorf("%s: printed %q, want %q", c.line, out, c.want)
		}
	}
}
