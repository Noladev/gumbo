//go:build !windows

package dispatch

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Covers REQ-QOT-002.
func TestShellLinesRunWithShC(t *testing.T) {
	line := `printf '%s\n' "two words"`
	cmd := shellCommand(context.Background(), line)
	if want := []string{"sh", "-c", line}; !slices.Equal(cmd.Args, want) {
		t.Errorf("args %q, want %q", cmd.Args, want)
	}
	res, out := runCheck(context.Background(), t.TempDir(), line, time.Minute, false)
	if res.ExitCode != 0 || out != "two words" || res.Command != line {
		t.Errorf("exit %d, printed %q, recorded %q", res.ExitCode, out, res.Command)
	}
}
