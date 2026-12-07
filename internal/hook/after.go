package hook

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// MaxReport is how much of a check's output an after-tool guard shows the agent.
const MaxReport = 4000

// checkAfterEdit runs a project's own check command after an agent writes or edits a file
// under one of the given paths, and reports the output when the check fails. It never
// parses the file: what "passing" means is the command's business.
//
//	gumbo hook check-after-edit --host H --paths specs,decisions [--only-if roux.yaml] [--timeout 20s] -- roux check
func checkAfterEdit(ev *Event, args []string, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet("check-after-edit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	paths := fs.String("paths", "", "comma-separated directories, relative to the agent's working directory")
	timeout := fs.Duration("timeout", 20*time.Second, "how long the check may run")
	onlyIf := fs.String("only-if", "", "run only when this file exists in the agent's working directory")
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	command := fs.Args()
	if *paths == "" || len(command) == 0 {
		return "", errors.New("usage: check-after-edit --paths DIR[,DIR] [--only-if FILE] [--timeout D] -- COMMAND [ARGS]")
	}
	if ev.Kind != Write && ev.Kind != Edit || !under(ev.CWD, ev.Path, strings.Split(*paths, ",")) {
		return "", nil
	}
	if *onlyIf != "" {
		if _, err := os.Stat(filepath.Join(ev.CWD, *onlyIf)); err != nil {
			return "", nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = ev.CWD
	cmd.WaitDelay = 2 * time.Second // don't hang on a grandchild holding the pipe
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return "", nil
	case ctx.Err() != nil:
		fmt.Fprintf(stderr, "gumbo check-after-edit: %q ran longer than %s; not reported\n", strings.Join(command, " "), *timeout)
		return "", nil
	case !errors.As(err, &exit):
		fmt.Fprintf(stderr, "gumbo check-after-edit: couldn't run %q: %v; not reported\n", strings.Join(command, " "), err)
		return "", nil
	}

	head := fmt.Sprintf("Gumbo: `%s` failed after this edit (exit status %d). Fix what it reports:\n",
		strings.Join(command, " "), exit.ExitCode())
	body := strings.TrimSpace(string(out))
	if body == "" {
		return head + "(it printed nothing)", nil
	}
	if len(body) > MaxReport {
		body = fmt.Sprintf("%s\n[output cut: %d more bytes]", body[:MaxReport], len(body)-MaxReport)
	}
	return head + body, nil
}

// under reports whether file (absolute, or relative to cwd) lies inside one of dirs,
// each relative to cwd.
func under(cwd, file string, dirs []string) bool {
	if file == "" || cwd == "" {
		return false
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(cwd, file)
	}
	rel, err := filepath.Rel(cwd, file)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return false
	}
	for _, d := range dirs {
		d = strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(d))), "/")
		if d == "" || d == "." || d == ".." || strings.HasPrefix(d, "../") {
			continue
		}
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}
