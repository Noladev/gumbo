//go:build windows

package dispatch

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand runs line through cmd.exe. Go's own argument quoting puts backslashes before a
// line's inner quotes, which cmd doesn't read, so the whole command line is set by hand:
// cmd /S /C "<line>", which cmd reads by dropping the outer quotes and running the rest as typed
// (SPEC-gumbo-check-quotes).
func shellCommand(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: shellCmdLine(line)}
	return cmd
}

// shellCmdLine is the process command line for line: the line as written, with nothing escaped.
func shellCmdLine(line string) string {
	return `cmd /S /C "` + line + `"`
}
