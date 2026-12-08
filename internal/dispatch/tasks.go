package dispatch

// Building by task (SPEC-gumbo-dispatch-tasks): a project names a command in .gumbo/tasks that
// prints a spec's tasks as JSON, and the dispatcher builds the open ones in order, one author
// run per task. The command reads the spec; Gumbo never does (REQ-DSP-007).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// TasksFile names the command that lists a spec's tasks, for example `roux tasks`.
const TasksFile = ".gumbo/tasks"

// Task is one entry of the tasks command's output. Other fields are ignored.
type Task struct {
	ID     string
	Done   bool
	Prompt string
}

// ParseTasks reads the tasks command's output: a JSON list whose entries each hold a string
// id, a boolean done and a string prompt (REQ-DTK-002).
func ParseTasks(out []byte) ([]Task, error) {
	var raw []struct {
		ID     *string `json:"id"`
		Done   *bool   `json:"done"`
		Prompt *string `json:"prompt"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &raw); err != nil {
		return nil, fmt.Errorf("its output isn't a JSON list of tasks: %v", err)
	}
	if raw == nil {
		return nil, errors.New("its output isn't a JSON list of tasks")
	}
	tasks := make([]Task, 0, len(raw))
	seen := map[string]bool{}
	for i, t := range raw {
		if t.ID == nil || *t.ID == "" || t.Done == nil || t.Prompt == nil {
			return nil, fmt.Errorf("task %d lacks a string id, a boolean done or a string prompt", i+1)
		}
		if seen[*t.ID] {
			return nil, fmt.Errorf("task %s is listed twice", *t.ID)
		}
		seen[*t.ID] = true
		tasks = append(tasks, Task{ID: *t.ID, Done: *t.Done, Prompt: *t.Prompt})
	}
	return tasks, nil
}

// listTasks runs the tasks command in dir with the spec's path as its last argument.
func listTasks(ctx context.Context, dir, command, specPath string, limit time.Duration) ([]Task, error) {
	res, out := runCheckOutput(ctx, dir, command+" "+shellQuote(specPath), limit)
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("`%s %s` exited %d: %s", command, specPath, res.ExitCode, firstLines(out, 5))
	}
	tasks, err := ParseTasks([]byte(out.stdout))
	if err != nil {
		return nil, fmt.Errorf("`%s %s`: %v", command, specPath, err)
	}
	return tasks, nil
}

// taskDone reports whether the tasks command now lists id as done (REQ-DTK-009).
func taskDone(ctx context.Context, dir, command, specPath, id string, limit time.Duration) error {
	tasks, err := listTasks(ctx, dir, command, specPath, limit)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.ID == id {
			if t.Done {
				return nil
			}
			return fmt.Errorf("the tasks command doesn't report %s done; mark it done once its tests pass", id)
		}
	}
	return fmt.Errorf("the tasks command no longer lists %s", id)
}

// removeRun undoes a dispatch that won't start after all: its worktree, branch and run folder
// (REQ-DTK-003, REQ-DTK-005).
func removeRun(ctx context.Context, repo string, r *Result) {
	git(ctx, repo, "worktree", "remove", "--force", r.Worktree)
	git(ctx, repo, "branch", "-D", r.Branch)
	os.RemoveAll(r.RunDir)
	r.Worktree, r.Branch, r.RunDir = "", "", ""
}

// shellQuote quotes a path for sh or cmd: paths with only safe characters stay as they are.
func shellQuote(s string) string {
	safe := true
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_./\\:", c)) {
			safe = false
		}
	}
	if safe {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func firstLines(o output, n int) string {
	s := strings.TrimSpace(o.stderr + "\n" + o.stdout)
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, " / ")
}
