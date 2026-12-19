package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/record"
)

// fake is an engine whose runs call do, and which answers with a canned verdict.
type fake struct {
	id      string
	version string // what Describe reports
	do      func(n int, req engine.Request) error
	verdict string
	reqs    []engine.Request
	ws      []engine.Window
}

func (f *fake) ID() string { return f.id }
func (f *fake) Describe(context.Context) engine.Info {
	return engine.Info{ID: f.id, Version: f.version}
}
func (f *fake) Budget(context.Context) ([]engine.Window, error) {
	return f.ws, nil
}
func (f *fake) Run(_ context.Context, req engine.Request) (*engine.Result, error) {
	f.reqs = append(f.reqs, req)
	if f.do != nil {
		if err := f.do(len(f.reqs), req); err != nil {
			return nil, err
		}
	}
	res := &engine.Result{Text: "done", Turns: 1, Duration: time.Second}
	if f.verdict != "" {
		res.Structured = json.RawMessage(f.verdict)
	}
	return res, nil
}

const approve = `{"decision":"approve","reasons":[],"notes":[]}`

// The check passes once pass.txt is committed on the branch: cross-platform, git only.
const passCheck = "git cat-file -e HEAD:pass.txt"

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repo makes a git repo with a spec and the given checks file (none when checks is "-").
func repo(t *testing.T, checks string) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "git", "init", "-q", "-b", "main")
	run(t, dir, "git", "config", "user.name", "Test")
	run(t, dir, "git", "config", "user.email", "test@example.invalid")
	write(t, filepath.Join(dir, "specs", "a.md"), "# A spec in any format\nMake pass.txt.\n")
	if checks != "-" {
		write(t, filepath.Join(dir, ".gumbo", "checks"), checks)
	}
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "init")
	return dir
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writes(file string) func(int, engine.Request) error {
	return func(_ int, req engine.Request) error {
		return os.WriteFile(filepath.Join(req.Dir, file), []byte("x\n"), 0o644)
	}
}

func dispatch(t *testing.T, dir string, author, judge *fake, min float64) *Result {
	t.Helper()
	r, err := Run(context.Background(), Config{Repo: dir, SpecPath: "specs/a.md", Author: author, Judge: judge, MinRemaining: min})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func records(t *testing.T, r *Result) []*record.Record {
	t.Helper()
	var out []*record.Record
	files, _ := filepath.Glob(filepath.Join(r.RunDir, "*.json"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		rec, err := record.Parse(b)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out = append(out, rec)
	}
	return out
}

// SPEC-gumbo-dispatch SCN-001. Covers REQ-DSP-001, REQ-DSP-005, REQ-DSP-006, REQ-DSP-007,
// REQ-DSP-008, REQ-DSP-020, REQ-DSP-010, REQ-DSP-011, REQ-DSP-012, REQ-DSP-014, REQ-DSP-015, REQ-DSP-016,
// REQ-DSP-017, REQ-DSP-018, REQ-DSP-019, REQ-DSP-021.
func TestDispatchApproved(t *testing.T) {
	dir := repo(t, "# the project's checks\n\n"+passCheck+"\n")
	head := run(t, dir, "git", "rev-parse", "HEAD")
	author := &fake{id: "author", do: writes("pass.txt")}
	judge := &fake{id: "judge", verdict: approve}

	r := dispatch(t, dir, author, judge, 0)
	if r.Code != Ready || len(r.Attempts) != 1 || r.Attempts[0].Status != "approved" {
		t.Fatalf("code %d, attempts %+v", r.Code, r.Attempts)
	}
	req := author.reqs[0]
	if req.Mode != engine.Edit || req.Dir != r.Worktree || len(req.AllowCommands) != 1 || req.AllowCommands[0] != AuthorCommand(r.Hash, false) ||
		!strings.Contains(req.Prompt, "# A spec in any format\nMake pass.txt.") || !strings.Contains(req.Prompt, "specs/a.md") ||
		req.Timeout != 30*time.Minute {
		t.Fatalf("author request: %+v", req)
	}
	if !strings.Contains(judge.reqs[0].Prompt, "+++ b/pass.txt") || judge.reqs[0].Mode != engine.ReadOnly {
		t.Fatalf("judge didn't see the diff read-only: %+v", judge.reqs[0])
	}
	if got := run(t, dir, "git", "show", r.Branch+":pass.txt"); got != "x" {
		t.Fatalf("branch lacks the author's file: %q", got)
	}

	recs := records(t, r)
	var author1 *record.Record
	for _, rec := range recs {
		if rec.Action == "author" {
			author1 = rec
		}
	}
	if len(recs) != 2 || author1 == nil || author1.Checks == nil || author1.Checks.Hash != r.Hash ||
		len(author1.Checks.Results) != 1 || author1.Checks.Results[0].ExitCode != 0 || author1.Verdict.Decision != "approve" {
		t.Fatalf("records: %+v", author1)
	}
	ev, _ := os.ReadFile(r.Evidence)
	if strings.Contains(string(ev), filepath.ToSlash(dir)) || !strings.Contains(string(ev), "`.gumbo/worktrees/"+r.RunID+"`") {
		t.Fatalf("evidence must name the worktree relative to the repo, not by local path:\n%s", ev)
	}
	for _, want := range []string{"READY", r.Branch, "specs/a.md", r.Hash, passCheck, "**approve**", author1.ID} {
		if !strings.Contains(string(ev), want) {
			t.Fatalf("evidence lacks %q:\n%s", want, ev)
		}
	}

	// The worktree stays; nothing was pushed; the person's checkout is untouched.
	if _, err := os.Stat(filepath.Join(r.Worktree, "pass.txt")); err != nil {
		t.Fatal("worktree was removed")
	}
	if run(t, dir, "git", "branch", "--show-current") != "main" || run(t, dir, "git", "rev-parse", "HEAD") != head ||
		run(t, dir, "git", "status", "--porcelain") != "" {
		t.Fatal("the person's checkout changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "pass.txt")); err == nil {
		t.Fatal("the author's file leaked into the person's checkout")
	}
	if err := exec.Command("git", "-C", dir, "check-ignore", "-q", ".gumbo/checks").Run(); err == nil {
		t.Fatal(".gumbo/checks is ignored; projects must be able to commit it")
	}
	if run(t, dir, "git", "remote") != "" {
		t.Fatal("a remote appeared")
	}
}

// SPEC-gumbo-dispatch SCN-002. Covers REQ-DSP-013, REQ-DSP-016.
func TestDispatchRetriesOnce(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	author := &fake{id: "author", do: func(n int, req engine.Request) error {
		if n == 1 {
			return writes("wrong.txt")(n, req)
		}
		return writes("pass.txt")(n, req)
	}}
	r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0)
	if r.Code != Ready || len(r.Attempts) != 2 || r.Attempts[0].Status != "failed" {
		t.Fatalf("code %d, attempts %+v", r.Code, r.Attempts)
	}
	second := author.reqs[1].Prompt
	if !strings.Contains(second, "second and last attempt") || !strings.Contains(second, passCheck) || !strings.Contains(second, "pass.txt") {
		t.Fatalf("second prompt lacks the failure:\n%s", second)
	}

	// Failing twice stops after exactly two attempts; a veto counts as a failure too.
	dir = repo(t, passCheck+"\n")
	author = &fake{id: "author", do: writes("wrong.txt")}
	if r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0); r.Code != NotReady || len(r.Attempts) != 2 || len(author.reqs) != 2 {
		t.Fatalf("two failures: code %d, attempts %d", r.Code, len(r.Attempts))
	}
	dir = repo(t, passCheck+"\n")
	author = &fake{id: "author", do: writes("pass.txt")}
	veto := &fake{id: "judge", verdict: `{"decision":"veto","reasons":["REQ-X: missing"],"notes":[]}`}
	r = dispatch(t, dir, author, veto, 0)
	if r.Code != NotReady || len(r.Attempts) != 2 || !strings.Contains(author.reqs[1].Prompt, "REQ-X: missing") {
		t.Fatalf("veto: code %d, attempts %d", r.Code, len(r.Attempts))
	}
}

// SPEC-gumbo-lagniappe-no-verdict SCN-003. Covers REQ-NOV-005.
func TestDispatchReviewWithNoVerdict(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	author := &fake{id: "author", do: writes("pass.txt")}
	judge := &fake{id: "judge", verdict: approve, do: func(n int, _ engine.Request) error {
		if n == 1 {
			return errors.New("the judge fell over")
		}
		return nil
	}}
	r := dispatch(t, dir, author, judge, 0)
	if r.Code != Ready || len(r.Attempts) != 2 || len(judge.reqs) != 2 || r.Attempts[1].Status != "approved" {
		t.Fatalf("code %d, attempts %d, judge runs %d", r.Code, len(r.Attempts), len(judge.reqs))
	}
	first := r.Attempts[0]
	if first.Status != "no verdict" || !strings.Contains(first.Problem, "the judge fell over") || len(first.Reasons) != 0 {
		t.Fatalf("first attempt: status %q, problem %q, reasons %v", first.Status, first.Problem, first.Reasons)
	}
	if first.Record.Verdict != nil || first.Record.Result.Status == "vetoed" || first.Record.Result.Status == "ok" ||
		first.JudgeRec == nil || first.JudgeRec.Verdict != nil {
		t.Fatalf("first attempt's records carry a verdict: %+v, %+v", first.Record, first.JudgeRec)
	}
	if !strings.Contains(author.reqs[1].Prompt, "the judge fell over") {
		t.Fatalf("the retry prompt lacks the cause:\n%s", author.reqs[1].Prompt)
	}

	ev, _ := os.ReadFile(r.Evidence)
	firstPart, _, _ := strings.Cut(string(ev), "## Attempt 2")
	for _, want := range []string{"## Attempt 1: no verdict", "Review by judge: **no verdict**", "the judge fell over"} {
		if !strings.Contains(firstPart, want) {
			t.Fatalf("evidence lacks %q for the first review:\n%s", want, ev)
		}
	}
	if strings.Contains(strings.ToLower(firstPart), "veto") {
		t.Fatalf("evidence shows the first review as a veto:\n%s", ev)
	}
}

// SPEC-gumbo-dispatch SCN-003. Covers REQ-DSP-009.
func TestDispatchLockedChecks(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	author := &fake{id: "author", do: func(_ int, req engine.Request) error {
		return os.WriteFile(filepath.Join(req.Dir, ".gumbo", "checks"), []byte("true\n"), 0o644)
	}}
	judge := &fake{id: "judge", verdict: approve}
	r := dispatch(t, dir, author, judge, 0)
	if r.Code != NotReady || len(r.Attempts) != 1 || r.Attempts[0].Status != "invalid" || len(r.Attempts[0].Checks) != 0 ||
		len(judge.reqs) != 0 || len(author.reqs) != 1 {
		t.Fatalf("code %d, attempts %+v, judge runs %d", r.Code, r.Attempts, len(judge.reqs))
	}
}

// SPEC-gumbo-dispatch SCN-004. Covers REQ-DSP-002, REQ-DSP-003, REQ-DSP-004.
func TestDispatchRefuses(t *testing.T) {
	low := []engine.Window{{Pool: "Gemini Models", Window: "5h", RemainingPct: 5}}
	cases := map[string]struct {
		checks        string
		author, judge *fake
		min           float64
		want          string
	}{
		"no checks file": {"-", &fake{id: "a"}, &fake{id: "b"}, 0, "no .gumbo/checks"},
		"only comments":  {"# nothing yet\n\n", &fake{id: "a"}, &fake{id: "b"}, 0, "lists no command"},
		"same engine":    {passCheck, &fake{id: "a"}, &fake{id: "a"}, 0, "different engine"},
		"low budget":     {passCheck, &fake{id: "a"}, &fake{id: "b", ws: low}, 10, "Gemini Models 5h window has 5% left"},
	}
	for name, c := range cases {
		dir := repo(t, c.checks)
		r := dispatch(t, dir, c.author, c.judge, c.min)
		if r.Code != NotStarted || !strings.Contains(r.Refused, c.want) || len(c.author.reqs) != 0 {
			t.Errorf("%s: code %d, refused %q", name, r.Code, r.Refused)
		}
		if _, err := os.Stat(filepath.Join(dir, ".gumbo", "worktrees")); err == nil {
			t.Errorf("%s: a worktree was created", name)
		}
	}
}

func TestHashIgnoresLineEndings(t *testing.T) {
	if Hash([]byte("a\r\nb\r\n")) != Hash([]byte("a\nb\n")) || Hash([]byte("a")) == Hash([]byte("b")) {
		t.Fatal("hash")
	}
}
