package dispatch

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Exit statuses of the checks command (REQ-CHK-003, REQ-CHK-006).
const (
	ChecksPass = 0
	ChecksFail = 1
	NoChecks   = 2
)

// Checks prints the checks of the repository holding dir as the dispatcher reads them, with
// their lock hash, and with run set runs them the way a dispatch does (SPEC-gumbo-checks).
// It reads the working tree as it is; realHome runs the checks with the person's own home folder
// (SPEC-gumbo-check-env). With run, a locked hash other than "" must match the checks' hash, or no
// check runs (REQ-ACK-001). The int is the command's exit status; an error means
// the checks couldn't be read at all.
func Checks(ctx context.Context, dir string, run, realHome bool, locked string, timeout time.Duration, w io.Writer) (int, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return 0, fmt.Errorf("checks: run it inside a git repository: %v", err)
	}
	repo := filepath.FromSlash(strings.TrimSpace(string(top)))

	// REQ-CHK-001, REQ-CHK-003.
	raw, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(ChecksFile)))
	switch {
	case os.IsNotExist(err):
		fmt.Fprintf(w, "no checks: %s is missing\n", ChecksFile)
		return NoChecks, nil
	case err != nil:
		return 0, fmt.Errorf("checks: %v", err)
	}
	checks := ParseChecks(raw)
	if len(checks) == 0 {
		fmt.Fprintf(w, "no checks: %s lists no command\n", ChecksFile)
		return NoChecks, nil
	}

	// REQ-ACK-001: the check list the run locked, or none.
	if run && locked != "" && !strings.EqualFold(strings.TrimSpace(locked), Hash(raw)) {
		fmt.Fprintf(w, "the check list changed: %s is locked at SHA-256 %s but is now %s; no check ran\n", ChecksFile, strings.TrimSpace(locked), Hash(raw))
		return NoChecks, nil
	}

	// REQ-CHK-002.
	fmt.Fprintf(w, "%s: %d commands, SHA-256 %s\n", ChecksFile, len(checks), Hash(raw))
	if !run {
		for _, line := range checks {
			fmt.Fprintf(w, "  %s\n", line)
		}
		return ChecksPass, nil
	}

	// REQ-CHK-004 to REQ-CHK-006.
	failed := 0
	for _, line := range checks {
		res, out := runCheck(ctx, repo, line, timeout, realHome)
		state := "ok  "
		if res.ExitCode != 0 {
			state = "FAIL"
			failed++
		}
		fmt.Fprintf(w, "%s %s (exit %d, %.1fs)\n", state, line, res.ExitCode, res.DurationSeconds)
		if res.ExitCode != 0 && out != "" {
			for _, l := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
				fmt.Fprintf(w, "    %s\n", l)
			}
		}
	}
	if failed > 0 {
		fmt.Fprintf(w, "%d of %d checks failed\n", failed, len(checks))
		return ChecksFail, nil
	}
	fmt.Fprintf(w, "all %d checks passed\n", len(checks))
	return ChecksPass, nil
}
