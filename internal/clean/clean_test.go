package clean

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/history"
	"github.com/Noladev/gumbo/internal/record"
)

// fakeForge keeps pull requests and pushed branches in memory.
type fakeForge struct {
	prs    []history.PR
	pushed map[string]bool
	refuse map[string]string // branch -> the forge's reason for not deleting it
}

func (f *fakeForge) PullRequests(context.Context, string) ([]history.PR, error) { return f.prs, nil }
func (f *fakeForge) PushedBranches(context.Context, string) ([]string, error) {
	var out []string
	for b := range f.pushed {
		if strings.HasPrefix(b, BranchPrefix) {
			out = append(out, b)
		}
	}
	return out, nil
}
func (f *fakeForge) DeleteBranch(_ context.Context, _, name string) error {
	if why, ok := f.refuse[name]; ok {
		return fmt.Errorf("%s", why)
	}
	if !f.pushed[name] {
		return fmt.Errorf("no branch %s", name)
	}
	delete(f.pushed, name)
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

// fixture is a repository and a fake forge, with dispatches added by name.
type fixture struct {
	t     *testing.T
	dir   string
	forge *fakeForge
	n     int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	tgit(t, dir, "init", "-q", "-b", "main")
	tgit(t, dir, "config", "user.name", "Test")
	tgit(t, dir, "config", "user.email", "test@example.invalid")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("# x\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, ".gumbo"), 0o755)
	os.WriteFile(filepath.Join(dir, ".gumbo", ".gitignore"), []byte("/*\n"), 0o644)
	tgit(t, dir, "add", "README.md")
	tgit(t, dir, "commit", "-q", "-m", "init")
	return &fixture{t: t, dir: dir, forge: &fakeForge{pushed: map[string]bool{}, refuse: map[string]string{}}}
}

// dispatch makes what a dispatch leaves: a worktree on gumbo/<id>, a run record naming the
// branch, a pushed branch, and a pull request in state ("" for none).
func (f *fixture) dispatch(id, state string) string {
	f.t.Helper()
	br := BranchPrefix + id
	wt := filepath.Join(f.dir, ".gumbo", "worktrees", id)
	tgit(f.t, f.dir, "worktree", "add", "-q", "-b", br, wt, "main")
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	rec := record.Record{Schema: record.Schema, ID: "rec" + id + "00000", Primitive: "dispatch", Action: "author",
		StartedAt: now, EndedAt: now, Engine: record.Engine{ID: "claude-code"},
		Subject: &record.Subject{Spec: "specs/a.md", Ref: br}, Result: record.Result{Status: "ok"}}
	if err := rec.Validate(); err != nil {
		f.t.Fatal(err)
	}
	runDir := filepath.Join(f.dir, ".gumbo", "runs", id)
	os.MkdirAll(runDir, 0o755)
	data, _ := json.Marshal(rec)
	os.WriteFile(filepath.Join(runDir, rec.ID+".json"), data, 0o644)
	f.forge.pushed[br] = true
	if state != "" {
		f.n++
		f.forge.prs = append(f.forge.prs, history.PR{Number: f.n, Head: br, State: state})
	}
	return wt
}

func (f *fixture) run(apply bool) (int, string) {
	f.t.Helper()
	var out bytes.Buffer
	code, err := Run(context.Background(), Config{Repo: f.dir, Forge: f.forge, Apply: apply, W: &out})
	if err != nil {
		f.t.Fatal(err)
	}
	return code, out.String()
}

func (f *fixture) local(br string) bool {
	return tgit(f.t, f.dir, "branch", "--list", br) != ""
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// SPEC-gumbo-clean SCN-001.
func TestCleanMergedAndClosed(t *testing.T) {
	f := newFixture(t)
	merged := f.dispatch("merged01", "MERGED")
	closed := f.dispatch("closed01", "CLOSED")
	open := f.dispatch("open0001", "OPEN")
	none := f.dispatch("none0001", "")
	// A branch Gumbo didn't make, and a gumbo/ branch no run record names.
	tgit(t, f.dir, "branch", "feature/x")
	f.forge.pushed["feature/x"] = true
	tgit(t, f.dir, "branch", "gumbo/stray")
	f.forge.pushed["gumbo/stray"] = true
	f.forge.prs = append(f.forge.prs, history.PR{Number: 90, Head: "gumbo/stray", State: "MERGED"},
		history.PR{Number: 91, Head: "feature/x", State: "MERGED"})

	// covers REQ-CLN-001: listed with worktree, local and pushed branch, and nothing changes.
	code, out := f.run(false)
	if code != OK {
		t.Fatalf("code %d\n%s", code, out)
	}
	for _, want := range []string{
		"gumbo/merged01: pull request #1 merged", "worktree .gumbo/worktrees/merged01", "local branch gumbo/merged01", "pushed branch gumbo/merged01",
		"gumbo/closed01: pull request #2 closed", "worktree .gumbo/worktrees/closed01", "pushed branch gumbo/closed01",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("listing doesn't say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "stray") || strings.Contains(out, "feature/x") {
		t.Errorf("listing names a branch no dispatch record names:\n%s", out)
	}
	for _, wt := range []string{merged, closed, open, none} {
		if !exists(wt) {
			t.Errorf("listing removed %s", wt)
		}
	}
	if !f.local("gumbo/merged01") || !f.forge.pushed["gumbo/merged01"] {
		t.Error("listing removed a branch")
	}

	// covers REQ-CLN-002, REQ-CLN-003
	code, out = f.run(true)
	if code != OK {
		t.Fatalf("code %d\n%s", code, out)
	}
	for _, id := range []string{"merged01", "closed01"} {
		for _, want := range []string{"removed worktree .gumbo/worktrees/" + id, "removed local branch gumbo/" + id, "removed pushed branch gumbo/" + id} {
			if !strings.Contains(out, want) {
				t.Errorf("apply doesn't say %q:\n%s", want, out)
			}
		}
		if f.local("gumbo/"+id) || f.forge.pushed["gumbo/"+id] {
			t.Errorf("gumbo/%s is still there", id)
		}
	}
	if exists(merged) || exists(closed) {
		t.Error("a merged or closed dispatch's worktree is still there")
	}
	if !exists(open) || !exists(none) || !f.local("gumbo/open0001") || !f.forge.pushed["gumbo/none0001"] {
		t.Error("an open or missing dispatch was touched")
	}
	if !f.local("feature/x") || !f.forge.pushed["feature/x"] || !f.local("gumbo/stray") || !f.forge.pushed["gumbo/stray"] {
		t.Error("a branch no dispatch record names was removed")
	}

	// covers REQ-CLN-001: dispatches with nothing left aren't listed again.
	_, out = f.run(false)
	if strings.Contains(out, "merged01") || strings.Contains(out, "closed01") || !strings.Contains(out, "nothing to remove") {
		t.Errorf("after cleaning, the listing is:\n%s", out)
	}
}

// SPEC-gumbo-clean SCN-002.
func TestCleanWhatStays(t *testing.T) {
	f := newFixture(t)
	f.dispatch("open0001", "OPEN")
	f.dispatch("none0001", "")
	dirty := f.dispatch("dirty001", "MERGED")
	os.WriteFile(filepath.Join(dirty, "notes.txt"), []byte("work in progress\n"), 0o644)
	refused := f.dispatch("refuse01", "MERGED")
	f.forge.refuse["gumbo/refuse01"] = "protected branch (HTTP 422)"
	ok := f.dispatch("merged01", "MERGED")

	// covers REQ-CLN-005 without --apply too
	_, out := f.run(false)
	if !strings.Contains(out, "gumbo/dirty001: its worktree has uncommitted changes or untracked files") {
		t.Errorf("listing doesn't keep the dirty dispatch:\n%s", out)
	}

	// covers REQ-CLN-004, REQ-CLN-005, REQ-CLN-006
	code, out := f.run(true)
	if code != NotOK {
		t.Errorf("code %d, want %d\n%s", code, NotOK, out)
	}
	for _, want := range []string{
		"gumbo/open0001: pull request #1 is open",
		"gumbo/none0001: no pull request",
		"gumbo/dirty001: its worktree has uncommitted changes or untracked files",
		"couldn't remove pushed branch gumbo/refuse01: protected branch (HTTP 422)",
		"removed worktree .gumbo/worktrees/refuse01",
		"removed local branch gumbo/refuse01",
		"removed worktree .gumbo/worktrees/merged01",
		"removed pushed branch gumbo/merged01",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("apply doesn't say %q:\n%s", want, out)
		}
	}
	if !exists(dirty) || !f.local("gumbo/dirty001") || !f.forge.pushed["gumbo/dirty001"] {
		t.Error("the dirty dispatch's worktree or branches were removed")
	}
	if exists(refused) || exists(ok) || f.forge.pushed["gumbo/merged01"] || !f.forge.pushed["gumbo/refuse01"] {
		t.Error("the rest weren't removed, or the refused branch is gone")
	}
}

// A run record that isn't a dispatch's, or names a branch outside gumbo/, names no dispatch.
// covers REQ-CLN-003
func TestCleanOnlyDispatchRecords(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	for i, r := range []struct{ prim, ref string }{{"lagniappe", "gumbo/judged01"}, {"dispatch", "main"}} {
		rec := record.Record{Schema: record.Schema, ID: fmt.Sprintf("other%04d", i), Primitive: r.prim, Action: "author",
			StartedAt: now, EndedAt: now, Engine: record.Engine{ID: "none"},
			Subject: &record.Subject{Ref: r.ref}, Result: record.Result{Status: "ok"}}
		dir := filepath.Join(f.dir, ".gumbo", "runs", rec.ID)
		os.MkdirAll(dir, 0o755)
		data, _ := json.Marshal(rec)
		os.WriteFile(filepath.Join(dir, rec.ID+".json"), data, 0o644)
	}
	tgit(t, f.dir, "branch", "gumbo/judged01")
	f.forge.prs = []history.PR{{Number: 1, Head: "gumbo/judged01", State: "MERGED"}, {Number: 2, Head: "main", State: "MERGED"}}
	code, out := f.run(true)
	if code != OK || !f.local("gumbo/judged01") || !f.local("main") {
		t.Errorf("code %d, branches removed:\n%s", code, out)
	}
}
