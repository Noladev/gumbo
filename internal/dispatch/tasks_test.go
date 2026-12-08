package dispatch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/engine"
)

// TestTasksHelper is the tasks command in these tests: the test binary, run with
// GUMBO_TASKS_HELPER=1. GUMBO_TASKS_MODE picks its answer; in "ok" mode T0 is done and a task
// is done once the file <id>.done exists in the working directory.
func TestTasksHelper(t *testing.T) {
	if os.Getenv("GUMBO_TASKS_HELPER") != "1" {
		return
	}
	spec := os.Args[len(os.Args)-1]
	switch os.Getenv("GUMBO_TASKS_MODE") {
	case "oops":
		fmt.Println("oops")
	case "empty":
		fmt.Println("[]")
	case "alldone":
		fmt.Println(`[{"id":"T1","done":true,"prompt":"p"}]`)
	default:
		var out []map[string]any
		for _, id := range []string{"T0", "T1", "T2"} {
			_, err := os.Stat(id + ".done")
			out = append(out, map[string]any{"id": id, "done": id == "T0" || err == nil,
				"prompt": "Build " + id + " of " + spec + ", then create " + id + ".done."})
		}
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
	}
	os.Exit(0)
}

// tasksRepo is repo() plus a .gumbo/tasks file naming the helper.
func tasksRepo(t *testing.T, mode string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil || strings.ContainsAny(self, " \"'") {
		t.Skip("the test binary's path can't be used as a plain shell word")
	}
	t.Setenv("GUMBO_TASKS_HELPER", "1")
	t.Setenv("GUMBO_TASKS_MODE", mode)
	dir := repo(t, passCheck+"\n")
	write(t, filepath.Join(dir, ".gumbo", "tasks"), "# the project's tasks command\n"+self+" -test.run=^TestTasksHelper$ --\n")
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "tasks")
	return dir
}

// taskAuthor writes pass.txt and, when mark is true, the marker of the task its prompt names.
func taskAuthor(mark bool) *fake {
	return &fake{id: "author", do: func(_ int, req engine.Request) error {
		if err := os.WriteFile(filepath.Join(req.Dir, "pass.txt"), []byte("x\n"), 0o644); err != nil {
			return err
		}
		for _, id := range []string{"T1", "T2"} {
			if strings.Contains(req.Prompt, "Build "+id+" of") {
				if err := os.WriteFile(filepath.Join(req.Dir, id+".code"), []byte(id+"\n"), 0o644); err != nil {
					return err
				}
				if mark {
					return os.WriteFile(filepath.Join(req.Dir, id+".done"), nil, 0o644)
				}
			}
		}
		return nil
	}}
}

// SPEC-gumbo-dispatch-tasks SCN-001. Covers REQ-DTK-001, REQ-DTK-002, REQ-DTK-006, REQ-DTK-007,
// REQ-DTK-008, REQ-DTK-009, REQ-DTK-010, REQ-DTK-012, REQ-DTK-013.
func TestDispatchByTask(t *testing.T) {
	dir := tasksRepo(t, "ok")
	author, judge := taskAuthor(true), &fake{id: "judge", verdict: approve}
	r := dispatch(t, dir, author, judge, 0)

	if r.Code != Ready || len(author.reqs) != 2 || len(r.Attempts) != 2 || r.Attempts[0].Task != "T1" || r.Attempts[1].Task != "T2" {
		t.Fatalf("code %d, author runs %d, attempts %+v, refused %q", r.Code, len(author.reqs), r.Attempts, r.Refused)
	}
	for i, id := range []string{"T1", "T2"} {
		p := author.reqs[i].Prompt
		specAt, taskAt := strings.Index(p, "Make pass.txt."), strings.Index(p, "Build "+id+" of specs/a.md, then create "+id+".done.")
		if specAt < 0 || taskAt < specAt || strings.Contains(p, "Build T0 of") {
			t.Fatalf("author prompt %d lacks the spec then the task:\n%s", i+1, p)
		}
	}
	second := judge.reqs[1].Prompt
	if !strings.Contains(second, "+++ b/T2.code") || strings.Contains(second, "T1.code") || !strings.Contains(second, "<task>") ||
		!strings.Contains(second, "Make pass.txt.") {
		t.Fatalf("second review should see the spec, the task and only T2's change:\n%s", second)
	}
	if first := judge.reqs[0].Prompt; !strings.Contains(first, "+++ b/T1.code") {
		t.Fatalf("first review should see T1's change since the base:\n%s", first)
	}
	tasks := map[string]bool{}
	for _, rec := range records(t, r) {
		if rec.Subject == nil || rec.Subject.Task == "" {
			t.Fatalf("record %s names no task", rec.ID)
		}
		tasks[rec.Subject.Task] = true
	}
	ev, _ := os.ReadFile(r.Evidence)
	if !tasks["T1"] || !tasks["T2"] || !strings.Contains(string(ev), "(T1): approved") || !strings.Contains(string(ev), "(T2): approved") {
		t.Fatalf("records %v, evidence:\n%s", tasks, ev)
	}
}

// SPEC-gumbo-dispatch-tasks SCN-002. Covers REQ-DTK-009, REQ-DTK-011, REQ-DTK-013.
func TestDispatchTaskNeverDone(t *testing.T) {
	dir := tasksRepo(t, "ok")
	author := taskAuthor(false)
	r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0)
	if r.Code != NotReady || len(author.reqs) != 2 || len(r.Attempts) != 2 {
		t.Fatalf("code %d, author runs %d", r.Code, len(author.reqs))
	}
	for _, a := range r.Attempts {
		if a.Task != "T1" || a.Status != "failed" || !strings.Contains(a.Problem, "doesn't report T1 done") {
			t.Fatalf("attempt: %+v", a)
		}
	}
	if strings.Contains(author.reqs[1].Prompt, "Build T2 of") {
		t.Fatal("T2 ran after T1 failed")
	}
}

// SPEC-gumbo-dispatch-tasks SCN-003. Covers REQ-DTK-003, REQ-DTK-004, REQ-DTK-005.
func TestDispatchTasksNothingToBuild(t *testing.T) {
	for _, mode := range []string{"oops", "alldone"} {
		dir := tasksRepo(t, mode)
		author := taskAuthor(true)
		r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0)
		if r.Code != NotStarted || len(author.reqs) != 0 {
			t.Fatalf("%s: code %d, refused %q", mode, r.Code, r.Refused)
		}
		if out := run(t, dir, "git", "branch", "--list", "gumbo/*"); out != "" {
			t.Fatalf("%s: branch left behind: %s", mode, out)
		}
		if entries, _ := os.ReadDir(filepath.Join(dir, ".gumbo", "worktrees")); len(entries) != 0 {
			t.Fatalf("%s: worktree left behind", mode)
		}
	}

	dir := tasksRepo(t, "empty")
	author := taskAuthor(true)
	if r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0); r.Code != Ready || len(author.reqs) != 1 ||
		r.Attempts[0].Task != "" || strings.Contains(author.reqs[0].Prompt, "Build only this task") {
		t.Fatalf("empty list: code %d, author runs %d", r.Code, len(author.reqs))
	}
}

func TestParseTasks(t *testing.T) {
	for _, bad := range []string{`oops`, `{}`, `null`, `[{"id":"T1","done":"no","prompt":"p"}]`, `[{"id":"T1","done":true}]`,
		`[{"id":"","done":true,"prompt":"p"}]`, `[{"id":"T1","done":true,"prompt":"p"},{"id":"T1","done":false,"prompt":"p"}]`} {
		if _, err := ParseTasks([]byte(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
	tasks, err := ParseTasks([]byte(`[{"id":"T1","done":false,"prompt":"p","covers":["x"]}]`))
	if err != nil || len(tasks) != 1 || tasks[0] != (Task{ID: "T1", Prompt: "p"}) {
		t.Fatalf("%v %v", tasks, err)
	}
	if _, err := ParseTasks([]byte(`[]`)); err != nil {
		t.Fatal(err)
	}
}
