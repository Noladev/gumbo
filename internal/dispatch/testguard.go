package dispatch

// The guard (SPEC-gumbo-test-guard). The lock on .gumbo/checks covers which commands run, not the
// tests and tooling they run, so an author could pass the checks by changing them. A dispatch
// whose change touches a file the project lists in .gumbo/guarded goes to a person instead of
// being called ready. The guard is a git diff and a glob match: no engine, no quota.

import (
	"context"
	"strings"

	"github.com/Noladev/gumbo/internal/lagniappe"
)

// GuardFile lists the files that decide whether a project's checks pass, one glob per line.
const GuardFile = ".gumbo/guarded"

// readGuard reads the guarded globs as they are at the base (REQ-TGD-001). ok is false when
// the file is missing there.
func readGuard(ctx context.Context, repo, base string) (globs []string, ok bool) {
	raw, err := git(ctx, repo, "show", base+":"+GuardFile)
	if err != nil {
		return nil, false
	}
	return ParseChecks(raw), true
}

// Guarded lists the files the change from base to HEAD in dir touches that decide whether
// checks pass: a file the base had, matching a glob, that the change modifies, deletes or
// renames away (REQ-TGD-002), and any change under .gumbo/ (REQ-TGD-003). Globs match as
// lagniappe's --exclude does.
func Guarded(ctx context.Context, dir, base string, globs []string) ([]string, error) {
	// Without rename detection a rename is a deletion and an addition, so a guarded file
	// moved elsewhere shows up under its old path.
	out, err := git(ctx, dir, "diff", "--no-renames", "--name-status", "-z", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	var files []string
	for i := 0; i+1 < len(fields); i += 2 {
		status, file := fields[i], fields[i+1]
		if strings.HasPrefix(file, ".gumbo/") || (status != "A" && matchesGlob(globs, file)) {
			files = append(files, file)
		}
	}
	return files, nil
}

func matchesGlob(globs []string, file string) bool {
	for _, g := range globs {
		if lagniappe.Matches(g, file) {
			return true
		}
	}
	return false
}

// guardOK runs the guard on the branch's whole change and says whether the dispatch may be
// called ready. Listed files go in r.Guarded (REQ-TGD-004, REQ-TGD-005); a guard that can't
// run never lets a dispatch through (REQ-TGD-008).
func guardOK(ctx context.Context, r *Result) bool {
	files, err := Guarded(ctx, r.Worktree, r.Base, r.guardGlobs)
	if err != nil {
		r.Notices = append(r.Notices, "the guard couldn't list the change's files, so the dispatch isn't ready: "+err.Error())
		return false
	}
	r.Guarded = files
	return len(files) == 0
}
