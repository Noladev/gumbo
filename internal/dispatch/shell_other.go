//go:build !windows

package dispatch

import (
	"context"
	"os/exec"
)

// shellCommand runs line with sh -c, which reads it as written.
func shellCommand(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", line)
}
