package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
)

// fakeForge stands in for gh. ci answers for the nth commit pushed (1-based).
type fakeForge struct {
	loggedIn error
	ci       func(push int) []CICheck
	logs     map[string]string
	shas     []string
	opened   []string // titles
	draft    bool
	ready    bool
	bodies   []string
}

func (f *fakeForge) LoggedIn(context.Context, string) error { return f.loggedIn }
func (f *fakeForge) Open(_ context.Context, _, base, head, title, body string) (string, error) {
	f.opened = append(f.opened, base+"<-"+head+": "+title)
	f.draft = true
	b, _ := os.ReadFile(body)
	f.bodies = append(f.bodies, string(b))
	return "https://example.invalid/pr/1", nil
}
func (f *fakeForge) Checks(_ context.Context, _, _, sha string) ([]CICheck, error) {
	if len(f.shas) == 0 || f.shas[len(f.shas)-1] != sha {
		f.shas = append(f.shas, sha)
	}
	return f.ci(len(f.shas)), nil
}
func (f *fakeForge) FailedLog(_ context.Context, _ string, c CICheck) (string, error) {
	return f.logs[c.Name], nil
}
func (f *fakeForge) SetBody(_ context.Context, _, _, body string) error {
	b, _ := os.ReadFile(body)
	f.bodies = append(f.bodies, string(b))
	return nil
}
func (f *fakeForge) MarkReady(context.Context, string, string) error {
	f.ready, f.draft = true, false
	return nil
}

func passing(int) []CICheck {
	return []CICheck{{Name: "test", Bucket: CIPass, Link: "https://example.invalid/actions/runs/1/job/2"}}
}
func failing(int) []CICheck {
	return []CICheck{{Name: "build", Bucket: CIFail, Link: "https://example.invalid/actions/runs/1/job/3"}}
}

// withOrigin adds a bare repository as origin and returns its path.
func withOrigin(t *testing.T, dir string) string {
	t.Helper()
	bare := t.TempDir()
	run(t, bare, "git", "init", "-q", "--bare")
	run(t, dir, "git", "remote", "add", "origin", bare)
	return bare
}

func prDispatch(t *testing.T, dir, base string, author *fake, forge *fakeForge) *Result {
	t.Helper()
	r, err := Run(context.Background(), Config{
		Repo: dir, SpecPath: "specs/a.md", Base: base, Author: author, Judge: &fake{id: "judge", verdict: approve},
		PR: true, Forge: forge, CIGrace: 50 * time.Millisecond, CIPoll: 2 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func ciRounds(r *Result) int {
	n := 0
	for _, a := range r.Attempts {
		if a.CIRound > 0 {
			n++
		}
	}
	return n
}

// SPEC-gumbo-dispatch-pr SCN-001. Covers REQ-DPR-003, REQ-DPR-004, REQ-DPR-005, REQ-DPR-006,
// REQ-DPR-008, REQ-DPR-012, REQ-DPR-013, REQ-DPR-014.
func TestDispatchPRPasses(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	bare := withOrigin(t, dir)
	forge := &fakeForge{ci: passing}
	r := prDispatch(t, dir, "", &fake{id: "author", do: writes("pass.txt")}, forge)

	if r.Code != Ready || !r.PRReady || !forge.ready || forge.draft || r.PR == "" {
		t.Fatalf("code %d, ready %v, notices %v", r.Code, r.PRReady, r.Notices)
	}
	if len(forge.opened) != 1 || forge.opened[0] != "main<-"+r.Branch+": gumbo dispatch: build specs/a.md" ||
		!strings.Contains(forge.bodies[0], r.Branch) {
		t.Fatalf("opened %v", forge.opened)
	}
	head := run(t, r.Worktree, "git", "rev-parse", "HEAD")
	if got := run(t, bare, "git", "rev-parse", "refs/heads/"+r.Branch); got != head {
		t.Fatalf("origin has %s, branch is %s", got, head)
	}
	if out := run(t, bare, "git", "for-each-ref", "--format=%(refname)"); out != "refs/heads/"+r.Branch {
		t.Fatalf("pushed more than the dispatch's branch: %s", out)
	}
	final := forge.bodies[len(forge.bodies)-1]
	for _, want := range []string{"ready for review", "CI after push 1: passed", "[test](https://example.invalid/actions/runs/1/job/2) | pass"} {
		if !strings.Contains(final, want) {
			t.Fatalf("final description lacks %q:\n%s", want, final)
		}
	}
	ev, _ := os.ReadFile(r.Evidence)
	if string(ev) != final {
		t.Fatal("the pull request's description isn't the final evidence")
	}
}

// SPEC-gumbo-dispatch-pr SCN-002. Covers REQ-DPR-009, REQ-DPR-012, REQ-DPR-013, REQ-DPR-014.
func TestDispatchPRCIRound(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	bare := withOrigin(t, dir)
	forge := &fakeForge{logs: map[string]string{"build": "step 1\nerror: boom"}, ci: func(push int) []CICheck {
		if push == 1 {
			return failing(push)
		}
		return passing(push)
	}}
	author := &fake{id: "author", do: func(n int, req engine.Request) error {
		if n == 1 {
			return writes("pass.txt")(n, req)
		}
		return writes("fix.txt")(n, req)
	}}
	r := prDispatch(t, dir, "", author, forge)

	if r.Code != Ready || !r.PRReady || len(r.CI) != 2 || ciRounds(r) != 1 || len(forge.shas) != 2 {
		t.Fatalf("code %d, ready %v, CI waits %d, rounds %d, pushes %d", r.Code, r.PRReady, len(r.CI), ciRounds(r), len(forge.shas))
	}
	p := author.reqs[1].Prompt
	for _, want := range []string{"CI round 1 of 2", "`build` fail", "error: boom"} {
		if !strings.Contains(p, want) {
			t.Fatalf("CI-round prompt lacks %q:\n%s", want, p)
		}
	}
	if got := run(t, bare, "git", "show", "refs/heads/"+r.Branch+":fix.txt"); got != "x" {
		t.Fatalf("the CI round's fix wasn't pushed: %q", got)
	}
	ev, _ := os.ReadFile(r.Evidence)
	for _, want := range []string{"CI after push 1: failed", "(CI round 1): approved", "CI after push 2: passed"} {
		if !strings.Contains(string(ev), want) {
			t.Fatalf("evidence lacks %q:\n%s", want, ev)
		}
	}
}

// SPEC-gumbo-dispatch-pr SCN-003. Covers REQ-DPR-010, REQ-DPR-011, REQ-DPR-014.
func TestDispatchPRCIKeepsFailing(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	withOrigin(t, dir)
	forge := &fakeForge{ci: failing}
	author := &fake{id: "author", do: func(n int, req engine.Request) error {
		if n == 1 {
			return writes("pass.txt")(n, req)
		}
		return writes(strings.Repeat("f", n)+".txt")(n, req)
	}}
	r := prDispatch(t, dir, "", author, forge)
	if r.Code != NotReady || ciRounds(r) != MaxCIRounds || len(author.reqs) != 1+MaxCIRounds || !forge.draft || r.PRReady {
		t.Fatalf("code %d, rounds %d, author runs %d, draft %v", r.Code, ciRounds(r), len(author.reqs), forge.draft)
	}
}

// SPEC-gumbo-dispatch-pr SCN-004. Covers REQ-DPR-007, REQ-DPR-008.
func TestDispatchPRNoCI(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	withOrigin(t, dir)
	forge := &fakeForge{ci: func(int) []CICheck { return nil }}
	r := prDispatch(t, dir, "", &fake{id: "author", do: writes("pass.txt")}, forge)
	ev, _ := os.ReadFile(r.Evidence)
	if r.Code != Ready || !forge.ready || !strings.Contains(string(ev), "CI after push 1: no CI") {
		t.Fatalf("code %d, ready %v:\n%s", r.Code, forge.ready, ev)
	}
}

// SPEC-gumbo-ci-ignore SCN-001. Covers REQ-CIG-001, REQ-CIG-002.
func TestDispatchPRIgnoresNamedChecks(t *testing.T) {
	cases := map[string]string{"pending": CIPending, "failed": CIFail}
	for name, bucket := range cases {
		dir := repo(t, passCheck+"\n")
		withOrigin(t, dir)
		forge := &fakeForge{ci: func(int) []CICheck {
			return []CICheck{
				{Name: "test", Bucket: CIPass, Link: "https://example.invalid/actions/runs/1/job/2"},
				{Name: "CodeRabbit", Bucket: bucket},
				{Name: "CodeRabbit", Bucket: bucket},
			}
		}}
		r, err := Run(context.Background(), Config{
			Repo: dir, SpecPath: "specs/a.md", Author: &fake{id: "author", do: writes("pass.txt")},
			Judge: &fake{id: "judge", verdict: approve}, PR: true, Forge: forge,
			CIGrace: 50 * time.Millisecond, CIPoll: 2 * time.Millisecond, CIIgnore: []string{"CodeRabbit"},
		})
		if err != nil {
			t.Fatal(err)
		}
		ev, _ := os.ReadFile(r.Evidence)
		if r.Code != Ready || !forge.ready || len(r.CI) != 1 || r.CI[0].Outcome != "passed" || ciRounds(r) != 0 {
			t.Fatalf("%s: code %d, ready %v, CI %+v:\n%s", name, r.Code, forge.ready, r.CI, ev)
		}
		for _, want := range []string{"CI after push 1: passed", "| pass |"} {
			if !strings.Contains(string(ev), want) {
				t.Fatalf("%s: evidence lacks %q:\n%s", name, want, ev)
			}
		}
		if strings.Count(string(ev), "| CodeRabbit | ignored |") != 2 {
			t.Fatalf("%s: evidence doesn't list each ignored check as ignored:\n%s", name, ev)
		}
	}
}

// Covers REQ-CIG-001: names match exactly, and an unignored check still decides.
func TestDispatchPRIgnoreIsExact(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	withOrigin(t, dir)
	forge := &fakeForge{ci: func(int) []CICheck {
		return []CICheck{{Name: "test", Bucket: CIPass}, {Name: "CodeRabbit review", Bucket: CIFail}}
	}}
	r, err := Run(context.Background(), Config{
		Repo: dir, SpecPath: "specs/a.md", Author: &fake{id: "author", do: writes("pass.txt")},
		Judge: &fake{id: "judge", verdict: approve}, PR: true, Forge: forge,
		CIGrace: 50 * time.Millisecond, CIPoll: 2 * time.Millisecond, CIIgnore: []string{"CodeRabbit", "coderabbit review"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Code != NotReady || r.CI[0].Outcome != "failed" || r.CI[0].Checks[1].Bucket != CIFail {
		t.Fatalf("code %d, CI %+v", r.Code, r.CI[0])
	}
}

// SPEC-gumbo-ci-ignore SCN-002. Covers REQ-CIG-003.
func TestDispatchPROnlyIgnoredChecks(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	withOrigin(t, dir)
	forge := &fakeForge{ci: func(int) []CICheck { return []CICheck{{Name: "CodeRabbit", Bucket: CIFail}} }}
	r, err := Run(context.Background(), Config{
		Repo: dir, SpecPath: "specs/a.md", Author: &fake{id: "author", do: writes("pass.txt")},
		Judge: &fake{id: "judge", verdict: approve}, PR: true, Forge: forge,
		CIGrace: 50 * time.Millisecond, CIPoll: 2 * time.Millisecond, CIIgnore: []string{"CodeRabbit"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ev, _ := os.ReadFile(r.Evidence)
	if r.Code != Ready || !forge.ready || !strings.Contains(string(ev), "CI after push 1: no CI") ||
		!strings.Contains(string(ev), "| CodeRabbit | ignored |") {
		t.Fatalf("code %d, ready %v:\n%s", r.Code, forge.ready, ev)
	}
}

// Covers REQ-CIG-001: --ci-ignore is a comma-separated list of names.
func TestParseCIIgnore(t *testing.T) {
	got := ParseCIIgnore("CodeRabbit, lint bot,,")
	if len(got) != 2 || got[0] != "CodeRabbit" || got[1] != "lint bot" {
		t.Fatalf("%q", got)
	}
	if ParseCIIgnore("") != nil {
		t.Fatal("no names must ignore nothing")
	}
}

// SPEC-gumbo-dispatch-pr SCN-006. Covers REQ-DPR-015.
func TestDispatchPRLateCheck(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	withOrigin(t, dir)
	polls := 0
	forge := &fakeForge{ci: func(push int) []CICheck {
		if push > 1 {
			return passing(push)
		}
		polls++
		cs := passing(push)
		if polls > 1 { // the bot's check is missing from the first poll only
			cs = append(cs, CICheck{Name: "review-bot", Bucket: CIFail})
		}
		return cs
	}}
	author := &fake{id: "author", do: func(n int, req engine.Request) error {
		if n == 1 {
			return writes("pass.txt")(n, req)
		}
		return writes("fix.txt")(n, req)
	}}
	r := prDispatch(t, dir, "", author, forge)
	ev, _ := os.ReadFile(r.Evidence)
	if !strings.Contains(string(ev), "CI after push 1: failed") || ciRounds(r) != 1 {
		t.Fatalf("a late failing check was missed; rounds %d:\n%s", ciRounds(r), ev)
	}
}

// SPEC-gumbo-dispatch-pr SCN-005. Covers REQ-DPR-001, REQ-DPR-002.
func TestDispatchPRRefuses(t *testing.T) {
	cases := map[string]struct {
		origin, detach bool
		forge          *fakeForge
		want           string
	}{
		"no origin":  {false, false, &fakeForge{ci: passing}, "origin remote"},
		"logged out": {true, false, &fakeForge{ci: passing, loggedIn: errors.New("not logged in")}, "logged in"},
		"detached":   {true, true, &fakeForge{ci: passing}, "a branch for the pull request"},
	}
	for name, c := range cases {
		dir := repo(t, passCheck+"\n")
		if c.origin {
			withOrigin(t, dir)
		}
		base := ""
		if c.detach {
			base = run(t, dir, "git", "rev-parse", "HEAD")
			run(t, dir, "git", "checkout", "-q", "--detach")
		}
		author := &fake{id: "author", do: writes("pass.txt")}
		r := prDispatch(t, dir, base, author, c.forge)
		if r.Code != NotStarted || !strings.Contains(r.Refused, c.want) || len(author.reqs) != 0 {
			t.Errorf("%s: code %d, refused %q", name, r.Code, r.Refused)
		}
		if _, err := os.Stat(filepath.Join(dir, ".gumbo", "worktrees")); err == nil {
			t.Errorf("%s: a worktree was created", name)
		}
	}
}

func TestGitHubParsing(t *testing.T) {
	if JobID("https://github.com/o/r/actions/runs/12/job/345") != "345" || JobID("https://ci.example/build/9") != "" {
		t.Fatal("JobID")
	}
	cs, err := ParseChecksJSON([]byte(`[{"name":"test","bucket":"pending","link":"l"}]`), errors.New("exit status 8"))
	if err != nil || len(cs) != 1 || cs[0].Bucket != CIPending {
		t.Fatalf("pending checks: %v %v", cs, err)
	}
	if _, err := ParseChecksJSON([]byte("boom"), errors.New("exit status 1")); err == nil {
		t.Fatal("an error with no JSON must stay an error")
	}
}
