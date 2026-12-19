package intake

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/dispatch"
	"github.com/Noladev/gumbo/internal/engine"
)

// fakeTracker keeps issues, labels and comments in memory.
type fakeTracker struct {
	def      string
	issues   []Issue
	approver map[int]string
	perms    map[string]string
	labels   map[string]bool // labels the repository has
	comments map[int][]string
	history  map[int][]string // label changes per issue, as "+name" or "-name"
}

func newTracker(issues ...Issue) *fakeTracker {
	return &fakeTracker{def: "main", issues: issues, approver: map[int]string{}, perms: map[string]string{"maint": "write", "reader": "read"},
		labels: map[string]bool{"approved": true}, comments: map[int][]string{}, history: map[int][]string{}}
}

func (f *fakeTracker) DefaultBranch(context.Context, string) (string, error) { return f.def, nil }
func (f *fakeTracker) Open(_ context.Context, _, label string) ([]Issue, error) {
	var out []Issue
	for _, is := range f.issues {
		for _, l := range is.Labels {
			if l == label {
				out = append(out, is)
			}
		}
	}
	return out, nil
}
func (f *fakeTracker) Approver(_ context.Context, _ string, n int, _ string) (string, error) {
	return f.approver[n], nil
}
func (f *fakeTracker) Permission(_ context.Context, _, user string) (string, error) {
	return f.perms[user], nil
}
func (f *fakeTracker) Labels(context.Context, string) ([]string, error) {
	var out []string
	for l := range f.labels {
		out = append(out, l)
	}
	return out, nil
}
func (f *fakeTracker) CreateLabel(_ context.Context, _, name, _, _ string) error {
	f.labels[name] = true
	return nil
}
func (f *fakeTracker) AddLabel(_ context.Context, _ string, n int, label string) error {
	if !f.labels[label] {
		return fmt.Errorf("label %s doesn't exist", label)
	}
	f.history[n] = append(f.history[n], "+"+label)
	return nil
}
func (f *fakeTracker) RemoveLabel(_ context.Context, _ string, n int, label string) error {
	f.history[n] = append(f.history[n], "-"+label)
	return nil
}
func (f *fakeTracker) Comment(_ context.Context, _ string, n int, body string) error {
	f.comments[n] = append(f.comments[n], body)
	return nil
}

func tgit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repo makes a checkout on main with specs/a.md, pushed to a bare origin.
func repo(t *testing.T) string {
	t.Helper()
	dir, bare := t.TempDir(), t.TempDir()
	tgit(t, bare, "init", "-q", "--bare")
	tgit(t, dir, "init", "-q", "-b", "main")
	tgit(t, dir, "config", "user.name", "Test")
	tgit(t, dir, "config", "user.email", "test@example.invalid")
	os.MkdirAll(filepath.Join(dir, "specs"), 0o755)
	os.WriteFile(filepath.Join(dir, "specs", "a.md"), []byte("# A\n"), 0o644)
	tgit(t, dir, "add", "-A")
	tgit(t, dir, "commit", "-q", "-m", "init")
	tgit(t, dir, "remote", "add", "origin", bare)
	tgit(t, dir, "push", "-q", "origin", "main")
	return dir
}

// fakeDispatch records each dispatch configuration and answers with result.
type fakeDispatch struct {
	configs []dispatch.Config
	result  dispatch.Result
}

func (d *fakeDispatch) run(_ context.Context, c dispatch.Config) (*dispatch.Result, error) {
	d.configs = append(d.configs, c)
	r := d.result
	return &r, nil
}

func intake(t *testing.T, dir string, tr *fakeTracker, d *fakeDispatch) (int, string) {
	t.Helper()
	var log bytes.Buffer
	code, err := Run(context.Background(), Config{Repo: dir, Tracker: tr, Dispatch: d.run, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	return code, log.String()
}

var (
	old   = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	newer = old.Add(time.Hour)
	ready = dispatch.Result{Code: dispatch.Ready, RunID: "r1", Branch: "gumbo/r1", PR: "https://example.invalid/pull/9",
		Attempts: []*dispatch.Attempt{{N: 1, Status: "approved", Task: "TASK-1"}}}
)

// SPEC-gumbo-intake SCN-001. Covers REQ-INT-001, REQ-INT-003, REQ-INT-005, REQ-INT-013, REQ-INT-007,
// REQ-INT-008, REQ-INT-009, REQ-INT-011, REQ-INT-012.
func TestIntakeTakesTheOldestApprovedIssue(t *testing.T) {
	dir := repo(t)
	tr := newTracker(
		Issue{Number: 2, Title: "newer", Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: newer},
		Issue{Number: 1, Title: "older", Body: "Build it.\nSpec: specs/a.md\n", Labels: []string{"approved"}, CreatedAt: old},
		Issue{Number: 3, Title: "taken", Body: "Spec: specs/a.md", Labels: []string{"approved", "gumbo:failed"}, CreatedAt: old.Add(-time.Hour)},
	)
	tr.approver[1], tr.approver[2], tr.approver[3] = "maint", "maint", "maint"
	d := &fakeDispatch{result: ready}
	code, log := intake(t, dir, tr, d)

	if code != OK || len(d.configs) != 1 {
		t.Fatalf("code %d, dispatches %d:\n%s", code, len(d.configs), log)
	}
	c := d.configs[0]
	if c.Issue != 1 || c.SpecPath != "specs/a.md" || !c.PR || c.PRBase != "main" || c.Base != tgit(t, dir, "rev-parse", "origin/main") {
		t.Fatalf("dispatch config: %+v", c)
	}
	if got := strings.Join(tr.history[1], " "); got != "+gumbo:building +gumbo:review -gumbo:building" {
		t.Fatalf("labels on #1: %s", got)
	}
	if !tr.labels[Building] || !tr.labels[Review] {
		t.Fatal("missing gumbo labels weren't created")
	}
	if len(tr.comments[1]) != 1 || !strings.Contains(tr.comments[1][0], "https://example.invalid/pull/9") || !strings.Contains(tr.comments[1][0], "TASK-1") {
		t.Fatalf("comments on #1: %q", tr.comments[1])
	}
	if len(tr.comments[2])+len(tr.history[2])+len(tr.comments[3])+len(tr.history[3]) != 0 {
		t.Fatal("intake touched an issue it didn't take")
	}

	// The description the dispatcher writes closes the issue on merge.
	ev := dispatch.Evidence(dispatch.Config{Repo: dir, SpecPath: "specs/a.md", Issue: 1, Author: fakeEngine("a"), Judge: fakeEngine("b")},
		&dispatch.Result{RunID: "r1", Worktree: filepath.Join(dir, ".gumbo", "worktrees", "r1")})
	if !strings.Contains(ev, "Closes #1") {
		t.Fatalf("evidence doesn't close the issue:\n%s", ev)
	}
}

// SPEC-gumbo-intake SCN-002. Covers REQ-INT-002.
func TestIntakeNeedsAMaintainersApproval(t *testing.T) {
	dir := repo(t)
	tr := newTracker(
		Issue{Number: 1, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: old},
		Issue{Number: 2, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: newer},
	)
	tr.approver[1] = "reader" // #2 has no labelling event at all: fail closed
	d := &fakeDispatch{result: ready}
	code, log := intake(t, dir, tr, d)
	if code != OK || len(d.configs) != 0 || !strings.Contains(log, "skipping #1: approved by reader, who has read permission") ||
		!strings.Contains(log, "skipping #2") || len(tr.history)+len(tr.comments) != 0 {
		t.Fatalf("code %d, dispatches %d, history %v:\n%s", code, len(d.configs), tr.history, log)
	}
}

// SPEC-gumbo-intake SCN-003. Covers REQ-INT-006, REQ-INT-010, REQ-INT-012.
func TestIntakeNoSpecOrNoStart(t *testing.T) {
	dir := repo(t)
	tr := newTracker(Issue{Number: 1, Body: "Please build widgets.", Labels: []string{"approved"}, CreatedAt: old})
	tr.approver[1] = "maint"
	d := &fakeDispatch{result: ready}
	code, _ := intake(t, dir, tr, d)
	if code != NotOK || len(d.configs) != 0 || strings.Join(tr.history[1], " ") != "+gumbo:building +gumbo:failed -gumbo:building" ||
		len(tr.comments[1]) != 1 || !strings.Contains(tr.comments[1][0], "Spec: specs/<name>.md") {
		t.Fatalf("no spec: code %d, history %v, comments %q", code, tr.history[1], tr.comments[1])
	}

	tr = newTracker(Issue{Number: 4, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: old},
		Issue{Number: 5, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: newer})
	tr.approver[4], tr.approver[5] = "maint", "maint"
	d = &fakeDispatch{result: dispatch.Result{Code: dispatch.NotStarted, Refused: "low allowance"}}
	var log bytes.Buffer
	code, err := Run(context.Background(), Config{Repo: dir, Tracker: tr, Dispatch: d.run, Limit: 2, Log: &log})
	if err != nil || code != NotOK || len(d.configs) != 1 || strings.Join(tr.history[4], " ") != "+gumbo:building -gumbo:building" ||
		len(tr.comments[4]) != 1 || !strings.Contains(tr.comments[4][0], "low allowance") || len(tr.history[5]) != 0 {
		t.Fatalf("no start: code %d, err %v, history %v, comments %q", code, err, tr.history, tr.comments[4])
	}
}

// A dispatch that ran but isn't ready leaves the issue failed, with the draft's link. Covers REQ-INT-009.
func TestIntakeDispatchNotReady(t *testing.T) {
	dir := repo(t)
	tr := newTracker(Issue{Number: 1, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: old},
		Issue{Number: 2, Body: "Spec: specs", Labels: []string{"approved"}, CreatedAt: newer})
	tr.approver[1], tr.approver[2] = "maint", "maint"
	notReady := ready
	notReady.Code = dispatch.NotReady
	d := &fakeDispatch{result: notReady}
	var log bytes.Buffer
	code, err := Run(context.Background(), Config{Repo: dir, Tracker: tr, Dispatch: d.run, Limit: 2, Log: &log})
	if err != nil || code != NotOK || strings.Join(tr.history[1], " ") != "+gumbo:building +gumbo:failed -gumbo:building" ||
		!strings.Contains(tr.comments[1][0], "isn't ready") || !strings.Contains(tr.comments[1][0], ready.PR) {
		t.Fatalf("code %d, history %v, comments %q", code, tr.history[1], tr.comments[1])
	}
	// A folder isn't a spec.
	if len(d.configs) != 1 || !strings.Contains(tr.comments[2][0], "couldn't find `specs`") {
		t.Fatalf("folder as spec: dispatches %d, comments %q", len(d.configs), tr.comments[2])
	}
}

// SPEC-gumbo-ci-ignore SCN-003: every dispatch intake makes ignores the checks intake was told
// to. Covers REQ-CIG-004.
func TestIntakePassesCIIgnoreToEachDispatch(t *testing.T) {
	dir := repo(t)
	tr := newTracker(Issue{Number: 1, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: old},
		Issue{Number: 2, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: newer})
	tr.approver[1], tr.approver[2] = "maint", "maint"
	d := &fakeDispatch{result: ready}
	code, err := Run(context.Background(), Config{Repo: dir, Tracker: tr, Dispatch: d.run, Limit: 2,
		Template: dispatch.Config{CIIgnore: []string{"CodeRabbit", "lint bot"}}})
	if err != nil || code != OK || len(d.configs) != 2 {
		t.Fatalf("code %d, err %v, dispatches %d", code, err, len(d.configs))
	}
	for _, c := range d.configs {
		if strings.Join(c.CIIgnore, "|") != "CodeRabbit|lint bot" || !c.PR {
			t.Fatalf("dispatch for #%d: CIIgnore %q, PR %v", c.Issue, c.CIIgnore, c.PR)
		}
	}
}

// SPEC-gumbo-intake SCN-004. Covers REQ-INT-004.
func TestIntakeNeedsTheDefaultBranch(t *testing.T) {
	dir := repo(t)
	tgit(t, dir, "checkout", "-q", "-b", "side")
	tr := newTracker(Issue{Number: 1, Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: old})
	tr.approver[1] = "maint"
	d := &fakeDispatch{result: ready}
	if code, _ := intake(t, dir, tr, d); code != NotStarted || len(d.configs) != 0 || len(tr.history)+len(tr.comments) != 0 {
		t.Fatalf("code %d", code)
	}
}

func TestSpecPath(t *testing.T) {
	for body, want := range map[string]string{
		"Spec: specs/a.md":                    "specs/a.md",
		"text\r\n  Spec:  `specs/b.md`  \r\n": "specs/b.md",
		"The Spec: isn't here":                "",
		"no spec":                             "",
	} {
		if got := SpecPath(body); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}

// fakeEngine is just enough of an engine for dispatch.Evidence, which only asks its ID.
type fakeEngine string

func (f fakeEngine) ID() string                                      { return string(f) }
func (f fakeEngine) Describe(context.Context) engine.Info            { return engine.Info{ID: string(f)} }
func (f fakeEngine) Budget(context.Context) ([]engine.Window, error) { return nil, nil }
func (f fakeEngine) Run(context.Context, engine.Request) (*engine.Result, error) {
	return nil, fmt.Errorf("not used")
}

// SPEC-gumbo-test-guard SCN-007. Covers REQ-TGD-012.
func TestReportNamesGuardedFiles(t *testing.T) {
	r := ready
	r.Code, r.Guarded = dispatch.NotReady, []string{"a_test.txt", ".gumbo/extra"}
	got := Report(&r)
	for _, want := range []string{"stays a draft", "a person needs to review it: `a_test.txt`, `.gumbo/extra`."} {
		if !strings.Contains(got, want) {
			t.Fatalf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(Report(&ready), "a person needs to review") {
		t.Fatal("a report with no guarded files mentions them")
	}
}
