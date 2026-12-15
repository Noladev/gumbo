package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/history"
	"github.com/Noladev/gumbo/internal/record"
)

// cleanForge keeps pull requests and pushed branches in memory; refuse makes every delete fail.
type cleanForge struct {
	prs    []history.PR
	pushed map[string]bool
	refuse string
}

func (f *cleanForge) PullRequests(context.Context, string) ([]history.PR, error) { return f.prs, nil }
func (f *cleanForge) PushedBranches(context.Context, string) ([]string, error) {
	var out []string
	for b := range f.pushed {
		out = append(out, b)
	}
	return out, nil
}
func (f *cleanForge) DeleteBranch(_ context.Context, _, name string) error {
	if f.refuse != "" {
		return fmt.Errorf("%s", f.refuse)
	}
	delete(f.pushed, name)
	return nil
}

// mergedDispatch leaves what a dispatch whose pull request merged leaves: a worktree, a run
// record naming its branch, and a pushed branch.
func mergedDispatch(t *testing.T, dir, id string, f *cleanForge) string {
	t.Helper()
	br := "gumbo/" + id
	wt := filepath.Join(dir, ".gumbo", "worktrees", id)
	tgit(t, dir, "worktree", "add", "-q", "-b", br, wt, "main")
	rec := record.Record{Schema: record.Schema, ID: id + "rec0", Primitive: "dispatch", Action: "author",
		StartedAt: old, EndedAt: old, Engine: record.Engine{ID: "claude-code"},
		Subject: &record.Subject{Spec: "specs/a.md", Ref: br}, Result: record.Result{Status: "ok"}}
	runDir := filepath.Join(dir, ".gumbo", "runs", id)
	os.MkdirAll(runDir, 0o755)
	data, _ := json.Marshal(rec)
	os.WriteFile(filepath.Join(runDir, rec.ID+".json"), data, 0o644)
	f.pushed[br] = true
	f.prs = append(f.prs, history.PR{Number: 7, Head: br, State: "MERGED"})
	return wt
}

func intakeCleaning(t *testing.T, dir string, f *cleanForge) (int, string, *fakeDispatch) {
	t.Helper()
	tr := newTracker(Issue{Number: 1, Title: "build a", Body: "Spec: specs/a.md", Labels: []string{"approved"}, CreatedAt: old})
	tr.approver[1] = "maint"
	d := &fakeDispatch{result: ready}
	var log bytes.Buffer
	code, err := Run(context.Background(), Config{Repo: dir, Tracker: tr, Dispatch: d.run, Forge: f, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	return code, log.String(), d
}

// SPEC-gumbo-clean SCN-003. covers REQ-CLN-007
func TestIntakeCleansUpFirst(t *testing.T) {
	dir := repo(t)
	f := &cleanForge{pushed: map[string]bool{}}
	wt := mergedDispatch(t, dir, "merged01", f)

	code, log, d := intakeCleaning(t, dir, f)
	if code != OK || len(d.configs) != 1 {
		t.Fatalf("code %d, dispatches %d:\n%s", code, len(d.configs), log)
	}
	removed := strings.Index(log, "removed worktree .gumbo/worktrees/merged01")
	taking := strings.Index(log, "taking #1")
	if removed < 0 || taking < removed {
		t.Errorf("intake didn't print the clean-up before taking the issue:\n%s", log)
	}
	for _, want := range []string{"removed local branch gumbo/merged01", "removed pushed branch gumbo/merged01"} {
		if !strings.Contains(log, want) {
			t.Errorf("intake doesn't say %q:\n%s", want, log)
		}
	}
	if _, err := os.Stat(wt); err == nil || tgit(t, dir, "branch", "--list", "gumbo/merged01") != "" || f.pushed["gumbo/merged01"] {
		t.Error("the merged dispatch's worktree or branches are still there")
	}
}

// covers REQ-CLN-007: an item that can't be removed is named, and the issue is still taken.
func TestIntakeTakesTheIssueWhenCleanUpFails(t *testing.T) {
	dir := repo(t)
	f := &cleanForge{pushed: map[string]bool{}, refuse: "forbidden (HTTP 403)"}
	mergedDispatch(t, dir, "merged01", f)

	code, log, d := intakeCleaning(t, dir, f)
	if code != OK || len(d.configs) != 1 {
		t.Fatalf("code %d, dispatches %d:\n%s", code, len(d.configs), log)
	}
	if !strings.Contains(log, "couldn't remove pushed branch gumbo/merged01: forbidden (HTTP 403)") {
		t.Errorf("intake doesn't name the branch it couldn't remove:\n%s", log)
	}
}
