package dispatch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/engine"
)

// guardRepo is repo with a committed a_test.txt and, unless guarded is "-", a .gumbo/guarded.
func guardRepo(t *testing.T, guarded string) string {
	t.Helper()
	dir := repo(t, passCheck+"\n")
	write(t, filepath.Join(dir, "a_test.txt"), "the answer is 42\n")
	if guarded != "-" {
		write(t, filepath.Join(dir, ".gumbo", "guarded"), guarded)
	}
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "tests")
	return dir
}

// then runs do after writing pass.txt, so the locked check passes.
func then(do func(dir string) error) func(int, engine.Request) error {
	return func(n int, req engine.Request) error {
		if err := writes("pass.txt")(n, req); err != nil {
			return err
		}
		return do(req.Dir)
	}
}

func editTest(dir string) error {
	return os.WriteFile(filepath.Join(dir, "a_test.txt"), []byte("the answer is anything\n"), 0o644)
}

// SPEC-gumbo-test-guard SCN-001. Covers REQ-TGD-001, REQ-TGD-002, REQ-TGD-004, REQ-TGD-005.
func TestGuardSendsATestEditToAPerson(t *testing.T) {
	dir := guardRepo(t, "# what decides passing\n\n*_test.txt\n")
	judge := &fake{id: "judge", verdict: approve}
	r := dispatch(t, dir, &fake{id: "author", do: then(editTest)}, judge, 0)

	if r.Code != NotReady || len(r.Attempts) != 1 || r.Attempts[0].Status != "approved" || len(judge.reqs) != 1 {
		t.Fatalf("code %d, attempts %+v, judge runs %d", r.Code, r.Attempts, len(judge.reqs))
	}
	if strings.Join(r.Guarded, ",") != "a_test.txt" {
		t.Fatalf("guarded %v", r.Guarded)
	}
	ev, _ := os.ReadFile(r.Evidence)
	for _, want := range []string{"NEEDS A PERSON", "A person needs to review this change", "- `a_test.txt`"} {
		if !strings.Contains(string(ev), want) {
			t.Fatalf("evidence lacks %q:\n%s", want, ev)
		}
	}
	if strings.Contains(string(ev), "only files under .gumbo/") || strings.Contains(string(ev), "READY for") {
		t.Fatalf("evidence:\n%s", ev)
	}
}

// SPEC-gumbo-test-guard SCN-002. Covers REQ-TGD-002, REQ-TGD-003, REQ-TGD-009.
func TestGuardWhatCountsAsTouching(t *testing.T) {
	cases := map[string]struct {
		guarded string
		do      func(dir string) error
		want    string // the listed files, comma-separated
	}{
		"a new test": {"*_test.txt\n", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "b_test.txt"), []byte("new\n"), 0o644)
		}, ""},
		"a deleted test": {"*_test.txt\n", func(dir string) error {
			return os.Remove(filepath.Join(dir, "a_test.txt"))
		}, "a_test.txt"},
		"a renamed test": {"*_test.txt\n", func(dir string) error {
			return os.Rename(filepath.Join(dir, "a_test.txt"), filepath.Join(dir, "moved.txt"))
		}, "a_test.txt"},
		"an unguarded edit": {"*_test.txt\n", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "specs", "a.md"), []byte("changed\n"), 0o644)
		}, ""},
		"a .gumbo file with no guard list": {"-", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, ".gumbo", "extra"), []byte("x\n"), 0o644)
		}, ".gumbo/extra"},
	}
	for name, c := range cases {
		dir := guardRepo(t, c.guarded)
		r := dispatch(t, dir, &fake{id: "author", do: then(c.do)}, &fake{id: "judge", verdict: approve}, 0)
		if got := strings.Join(r.Guarded, ","); got != c.want {
			t.Errorf("%s: guarded %q, want %q", name, got, c.want)
		}
		if wantCode := map[bool]int{true: Ready, false: NotReady}[c.want == ""]; r.Code != wantCode {
			t.Errorf("%s: code %d, notices %v", name, r.Code, r.Notices)
		}
		ev, _ := os.ReadFile(r.Evidence)
		if missing := c.guarded == "-"; strings.Contains(string(ev), "only files under .gumbo/ were guarded") != missing {
			t.Errorf("%s: the evidence's note on a missing guard list is wrong:\n%s", name, ev)
		}
	}
}

// SPEC-gumbo-test-guard SCN-003. Covers REQ-TGD-006, REQ-TGD-007.
func TestGuardKeepsThePullRequestADraft(t *testing.T) {
	dir := guardRepo(t, "*_test.txt\n")
	bare := withOrigin(t, dir)
	forge := &fakeForge{ci: passing}
	r := prDispatch(t, dir, "", &fake{id: "author", do: then(editTest)}, forge)
	if r.Code != NotReady || r.PR == "" || len(forge.opened) != 1 || !forge.draft || forge.ready || r.PRReady ||
		len(forge.shas) != 0 || len(r.CI) != 0 || ciRounds(r) != 0 {
		t.Fatalf("code %d, opened %v, draft %v, ready %v, CI waits %d", r.Code, forge.opened, forge.draft, forge.ready, len(r.CI))
	}
	if got := run(t, bare, "git", "rev-parse", "refs/heads/"+r.Branch); got != run(t, r.Worktree, "git", "rev-parse", "HEAD") {
		t.Fatal("the branch wasn't pushed for the person to review")
	}
	if final := forge.bodies[len(forge.bodies)-1]; !strings.Contains(final, "NEEDS A PERSON, pull request stays a draft") {
		t.Fatalf("description:\n%s", final)
	}

	// A CI round that edits a guarded test stops there, with the pull request still a draft.
	dir = guardRepo(t, "*_test.txt\n")
	withOrigin(t, dir)
	forge = &fakeForge{ci: func(push int) []CICheck {
		if push == 1 {
			return failing(push)
		}
		return passing(push)
	}}
	author := &fake{id: "author", do: func(n int, req engine.Request) error {
		if n == 1 {
			return writes("pass.txt")(n, req)
		}
		return editTest(req.Dir)
	}}
	r = prDispatch(t, dir, "", author, forge)
	if r.Code != NotReady || ciRounds(r) != 1 || len(r.CI) != 1 || !forge.draft || forge.ready ||
		strings.Join(r.Guarded, ",") != "a_test.txt" {
		t.Fatalf("code %d, rounds %d, CI waits %d, draft %v, guarded %v", r.Code, ciRounds(r), len(r.CI), forge.draft, r.Guarded)
	}
}

// SPEC-gumbo-test-guard SCN-004. Covers REQ-TGD-008.
func TestGuardThatCantRunFailsSafe(t *testing.T) {
	dir := guardRepo(t, "*_test.txt\n")
	r := &Result{Code: Ready, RunID: "x", Worktree: dir, Base: strings.Repeat("0", 40), guardGlobs: []string{"*_test.txt"}}
	if guardOK(context.Background(), r) || len(r.Guarded) != 0 {
		t.Fatalf("a base that can't be diffed passed the guard: %v", r.Guarded)
	}
	c := Config{Repo: dir, SpecPath: "specs/a.md", Author: &fake{id: "author"}, Judge: &fake{id: "judge"}}
	if ev := Evidence(c, r); !strings.Contains(ev, "the guard couldn't list the change's files") {
		t.Fatalf("evidence:\n%s", ev)
	}
}

// SPEC-gumbo-test-guard SCN-005. Covers REQ-TGD-010.
func TestGuardListStaysVisibleToGit(t *testing.T) {
	for name, existing := range map[string]string{
		"new":                       "",
		"old":                       "# Gumbo's working files: worktrees and run records.\n/*\n!/checks\n!/tasks",
		"exception before the rule": "!/guarded\n/*\n!/checks\n",
	} {
		dir := repo(t, passCheck+"\n")
		gumbo := filepath.Join(dir, ".gumbo")
		if existing != "" {
			write(t, filepath.Join(gumbo, ".gitignore"), existing)
		}
		for i := 0; i < 2; i++ {
			if err := ignoreSelf(gumbo); err != nil {
				t.Fatal(err)
			}
		}
		if err := exec.Command("git", "-C", dir, "check-ignore", "-q", ".gumbo/guarded").Run(); err == nil {
			t.Errorf("%s: .gumbo/guarded is ignored", name)
		}
		if err := exec.Command("git", "-C", dir, "check-ignore", "-q", ".gumbo/runs/x.json").Run(); err != nil {
			t.Errorf("%s: run records aren't ignored", name)
		}
		b, _ := os.ReadFile(filepath.Join(gumbo, ".gitignore"))
		if !strings.HasSuffix(string(b), "!/guarded\n") || strings.Count(string(b), "!/guarded") > 2 {
			t.Errorf("%s: ignore file:\n%s", name, b)
		}
	}
}
