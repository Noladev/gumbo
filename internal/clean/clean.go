// Package clean removes what a dispatch leaves behind once its pull request is merged or closed
// (SPEC-gumbo-clean): its worktree under .gumbo/worktrees, its local branch and its pushed
// branch. Without Apply it only lists them.
//
// It only touches a branch whose name starts with gumbo/ and that a dispatch run record in the
// repository names (REQ-CLN-003). Dispatches whose pull request is open, that never opened one,
// or whose worktree has work in it are kept (REQ-CLN-004, REQ-CLN-005).
package clean

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Noladev/gumbo/internal/history"
	"github.com/Noladev/gumbo/internal/record"
)

// BranchPrefix starts the name of every branch a dispatch makes.
const BranchPrefix = history.BranchPrefix

// Forge is the pull request and pushed branch side: GitHub through gh, or a fake in tests.
type Forge interface {
	// PullRequests returns every pull request in the repository, open, merged or closed.
	PullRequests(ctx context.Context, dir string) ([]history.PR, error)
	// PushedBranches returns the names of the pushed branches starting with gumbo/.
	PushedBranches(ctx context.Context, dir string) ([]string, error)
	// DeleteBranch deletes one pushed branch.
	DeleteBranch(ctx context.Context, dir, name string) error
}

// Config is one clean.
type Config struct {
	Repo  string // the repository's top level; run records are read from its .gumbo/runs
	Forge Forge
	Apply bool // remove what's listed; otherwise change nothing
	// OnlyRemoved prints only what was removed or couldn't be, not the plan or what's kept.
	OnlyRemoved bool
	W           io.Writer
}

// Exit statuses.
const (
	OK    = 0
	NotOK = 1 // an item couldn't be removed
)

// The kinds of item a dispatch leaves.
const (
	branch = "local branch"
	pushed = "pushed branch"
)

// Dispatch is one dispatch's branch and what is left of it.
type Dispatch struct {
	Branch   string
	PR       *history.PR // nil when the dispatch never opened one
	Worktree string      // the worktree's folder, "" when there is none
	Local    bool        // the local branch exists
	Pushed   bool        // the pushed branch exists
	Keep     string      // why it's kept; "" means it's to be removed
}

func (d Dispatch) left() bool { return d.Worktree != "" || d.Local || d.Pushed }

// safeBranch is a dispatch's branch name as clean will pass it to git and the forge.
var safeBranch = regexp.MustCompile(`^gumbo/[0-9A-Za-z][0-9A-Za-z._-]*$`)

// Plan finds every dispatch with something left, and whether it's to be removed or kept.
func Plan(ctx context.Context, repo string, forge Forge) ([]Dispatch, error) {
	branches, err := dispatchBranches(repo)
	if err != nil {
		return nil, err
	}
	if len(branches) == 0 {
		return nil, nil
	}
	prs, err := forge.PullRequests(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("listing pull requests: %w", err)
	}
	pushedList, err := forge.PushedBranches(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("listing pushed branches: %w", err)
	}
	isPushed := set(pushedList)
	out, err := git(ctx, repo, "for-each-ref", "--format=%(refname)", "refs/heads/"+BranchPrefix)
	if err != nil {
		return nil, err
	}
	local := map[string]bool{}
	for _, ref := range strings.Fields(out) {
		local[strings.TrimPrefix(ref, "refs/heads/")] = true
	}
	trees, err := worktrees(ctx, repo)
	if err != nil {
		return nil, err
	}

	var ds []Dispatch
	for _, b := range branches {
		d := Dispatch{Branch: b, PR: pullRequest(prs, b), Worktree: trees[b], Local: local[b], Pushed: isPushed[b]}
		if !d.left() {
			continue // REQ-CLN-001: nothing left to list
		}
		switch {
		case d.PR == nil:
			d.Keep = "no pull request"
		case strings.EqualFold(d.PR.State, "OPEN"):
			d.Keep = fmt.Sprintf("pull request #%d is open", d.PR.Number)
		case d.Worktree != "":
			status, err := git(ctx, d.Worktree, "status", "--porcelain")
			switch {
			case err != nil:
				d.Keep = "couldn't read its worktree's status: " + err.Error()
			case strings.TrimSpace(status) != "":
				d.Keep = "its worktree has uncommitted changes or untracked files" // REQ-CLN-005
			}
		}
		ds = append(ds, d)
	}
	return ds, nil
}

// Run lists, or with Apply removes, what merged and closed dispatches left behind, and returns
// the exit status. An error means clean couldn't read the run records, git or the forge.
func Run(ctx context.Context, c Config) (int, error) {
	if c.W == nil {
		c.W = io.Discard
	}
	ds, err := Plan(ctx, c.Repo, c.Forge)
	if err != nil {
		return 0, fmt.Errorf("clean: %w", err)
	}
	var remove, keep []Dispatch
	for _, d := range ds {
		if d.Keep == "" {
			remove = append(remove, d)
		} else {
			keep = append(keep, d)
		}
	}

	if !c.Apply {
		if len(remove) == 0 {
			fmt.Fprintln(c.W, "nothing to remove")
		} else {
			fmt.Fprintln(c.W, "to remove, their pull requests merged or closed:")
		}
		for _, d := range remove {
			fmt.Fprintf(c.W, "  %s: pull request #%d %s\n", d.Branch, d.PR.Number, strings.ToLower(d.PR.State))
			for _, it := range items(c.Repo, d) {
				fmt.Fprintf(c.W, "    %s %s\n", it.kind, it.name)
			}
		}
		printKept(c.W, keep)
		if len(remove) > 0 {
			fmt.Fprintln(c.W, "nothing changed; `gumbo clean --apply` removes them")
		}
		return OK, nil
	}

	// A worktree whose folder is gone still holds its branch until git forgets it.
	git(ctx, c.Repo, "worktree", "prune")
	code := OK
	for _, d := range remove {
		for _, it := range items(c.Repo, d) {
			var err error
			switch it.kind {
			case "worktree":
				_, err = git(ctx, c.Repo, "worktree", "remove", d.Worktree) // never --force
			case branch:
				_, err = git(ctx, c.Repo, "branch", "-D", d.Branch)
			case pushed:
				if err = c.Forge.DeleteBranch(ctx, c.Repo, d.Branch); err == nil {
					git(ctx, c.Repo, "update-ref", "-d", "refs/remotes/origin/"+d.Branch)
				}
			}
			if err != nil { // REQ-CLN-006: name it, say why, go on
				code = NotOK
				fmt.Fprintf(c.W, "couldn't remove %s %s: %s\n", it.kind, it.name, oneLine(err.Error()))
				continue
			}
			fmt.Fprintf(c.W, "removed %s %s\n", it.kind, it.name)
		}
	}
	if !c.OnlyRemoved {
		if len(remove) == 0 {
			fmt.Fprintln(c.W, "nothing to remove")
		}
		printKept(c.W, keep)
	}
	return code, nil
}

func printKept(w io.Writer, keep []Dispatch) {
	if len(keep) == 0 {
		return
	}
	fmt.Fprintln(w, "kept:")
	for _, d := range keep {
		fmt.Fprintf(w, "  %s: %s\n", d.Branch, d.Keep)
	}
}

type item struct{ kind, name string }

// items are what's left of a dispatch, in the order they're removed: the worktree first, as git
// won't delete a branch a worktree has checked out.
func items(repo string, d Dispatch) []item {
	var its []item
	if d.Worktree != "" {
		its = append(its, item{"worktree", display(repo, d.Worktree)})
	}
	if d.Local {
		its = append(its, item{branch, d.Branch})
	}
	if d.Pushed {
		its = append(its, item{pushed, d.Branch})
	}
	return its
}

// display shows a worktree relative to the repository when it's inside it.
// git reports a worktree's folder with links and short names resolved (macOS's /var is
// /private/var, Windows' temporary folder can be a short 8.3 name), so both sides are resolved
// before they're compared.
func display(repo, path string) string {
	if rel, ok := inside(repo, path); ok {
		return rel
	}
	r, err1 := filepath.EvalSymlinks(repo)
	p, err2 := filepath.EvalSymlinks(path)
	if err1 == nil && err2 == nil {
		if rel, ok := inside(r, p); ok {
			return rel
		}
	}
	return filepath.ToSlash(path)
}

// inside returns path relative to dir, with forward slashes, when it's inside dir.
func inside(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// dispatchBranches returns the gumbo/ branches the repository's dispatch run records name
// (REQ-CLN-003), sorted.
func dispatchBranches(repo string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(repo, ".gumbo", "runs", "*", "*.json"))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		rec, err := record.Parse(data)
		if err != nil || rec.Primitive != "dispatch" || rec.Subject == nil {
			continue
		}
		if b := rec.Subject.Ref; strings.HasPrefix(b, BranchPrefix) && safeBranch.MatchString(b) {
			seen[b] = true
		}
	}
	var out []string
	for b := range seen {
		out = append(out, b)
	}
	sort.Strings(out)
	return out, nil
}

// pullRequest returns the branch's open pull request if it has one, or else its latest.
func pullRequest(prs []history.PR, branch string) *history.PR {
	var found *history.PR
	for i := range prs {
		p := &prs[i]
		if p.Head != branch {
			continue
		}
		switch {
		case found == nil:
			found = p
		case strings.EqualFold(p.State, "OPEN") && !strings.EqualFold(found.State, "OPEN"):
			found = p
		case strings.EqualFold(p.State, "OPEN") == strings.EqualFold(found.State, "OPEN") && p.Number > found.Number:
			found = p
		}
	}
	return found
}

// worktrees maps each branch checked out in a worktree whose folder still exists to that folder.
func worktrees(ctx context.Context, repo string) (map[string]string, error) {
	out, err := git(ctx, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	trees := map[string]string{}
	for _, block := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n\n") {
		path, br, prunable := "", "", false
		for _, l := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(l, "worktree "):
				path = filepath.FromSlash(strings.TrimPrefix(l, "worktree "))
			case strings.HasPrefix(l, "branch refs/heads/"):
				br = strings.TrimPrefix(l, "branch refs/heads/")
			case l == "prunable" || strings.HasPrefix(l, "prunable "):
				prunable = true
			}
		}
		if path == "" || br == "" || prunable {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		trees[br] = path
	}
	return trees, nil
}

func set(names []string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}
