//go:build windows

package dispatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Covers REQ-QOT-001.
func TestShellCmdLineIsLineAsWritten(t *testing.T) {
	line := `go test -run "A|B" ./... && dir /b "C:\path with spaces"`
	want := `cmd /S /C "go test -run "A|B" ./... && dir /b "C:\path with spaces""`
	if got := shellCmdLine(line); got != want {
		t.Errorf("command line %q, want %q", got, want)
	}
	cmd := shellCommand(context.Background(), line)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CmdLine != want {
		t.Errorf("process command line %+v, want %q", cmd.SysProcAttr, want)
	}
}

// SPEC-gumbo-check-quotes SCN-001. Covers REQ-QOT-001.
func TestQuotesReachCmd(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "two words")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	line := `dir /b "two words" | findstr x.txt`
	res, out := runCheck(context.Background(), dir, line, time.Minute, false)
	if res.ExitCode != 0 {
		t.Errorf("exit %d: %s", res.ExitCode, out)
	}
	if out != "x.txt" {
		t.Errorf("printed %q, want x.txt", out)
	}
	if res.Command != line {
		t.Errorf("recorded command %q, want %q", res.Command, line)
	}
}
