// Package intake dispatches approved GitHub issues (SPEC-gumbo-intake): it takes the oldest
// open issue carrying the approval label, checks that someone with write access approved it,
// dispatches the spec the issue names with --pr, and reports back on the issue.
//
// Intake never changes the approval label, closes an issue, or comments on an issue it didn't
// take (REQ-INT-011).
package intake

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/clean"
	"github.com/Noladev/gumbo/internal/dispatch"
)

// Labels intake sets. Any label starting "gumbo:" marks an issue intake has already taken.
const (
	Building = "gumbo:building"
	Review   = "gumbo:review"
	Failed   = "gumbo:failed"
)

var labelInfo = map[string][2]string{ // color, description
	Building: {"fbca04", "Gumbo is building this issue's spec"},
	Review:   {"0e8a16", "Gumbo opened a pull request that's ready for review"},
	Failed:   {"d93f0b", "Gumbo couldn't finish this issue; see its comment"},
}

// Issue is an open issue as the tracker lists it.
type Issue struct {
	Number    int
	Title     string
	Body      string
	Labels    []string
	CreatedAt time.Time
}

// Tracker is the issue side: GitHub through gh, or a fake in tests.
type Tracker interface {
	DefaultBranch(ctx context.Context, dir string) (string, error)
	Open(ctx context.Context, dir, label string) ([]Issue, error)
	// Approver returns who last added label to the issue, or "" if no such event is found.
	Approver(ctx context.Context, dir string, issue int, label string) (string, error)
	// Permission returns the account's permission on the repository: admin, write, read or none.
	Permission(ctx context.Context, dir, user string) (string, error)
	CreateLabel(ctx context.Context, dir, name, color, description string) error
	Labels(ctx context.Context, dir string) ([]string, error)
	AddLabel(ctx context.Context, dir string, issue int, label string) error
	RemoveLabel(ctx context.Context, dir string, issue int, label string) error
	Comment(ctx context.Context, dir string, issue int, body string) error
}

// Config is one intake.
type Config struct {
	Repo     string
	Label    string // the approval label; "" means "approved"
	Limit    int    // most issues to take; 0 means 1
	Tracker  Tracker
	Dispatch func(context.Context, dispatch.Config) (*dispatch.Result, error)
	// Template is the dispatch configuration (engines, limits, forge); intake sets the repo,
	// spec, base, pull request and issue.
	Template dispatch.Config
	// Forge, when set, is where intake cleans up merged and closed dispatches before it takes
	// an issue (REQ-CLN-007); nil skips the clean-up.
	Forge clean.Forge
	Log   io.Writer
}

// Exit statuses.
const (
	OK         = 0
	NotOK      = 1
	NotStarted = 2
)

var specLine = regexp.MustCompile(`(?m)^\s*Spec:\s*(\S+)\s*$`)

// SpecPath returns the path an issue's body names on a `Spec: <path>` line.
func SpecPath(body string) string {
	if m := specLine.FindStringSubmatch(strings.ReplaceAll(body, "\r\n", "\n")); m != nil {
		return strings.Trim(m[1], "`")
	}
	return ""
}

// Run performs an intake and returns its exit status. An error means intake couldn't talk to
// git or the tracker at all.
func Run(ctx context.Context, c Config) (int, error) {
	if c.Label == "" {
		c.Label = "approved"
	}
	if c.Limit <= 0 {
		c.Limit = 1
	}
	if c.Log == nil {
		c.Log = io.Discard
	}
	t := c.Tracker

	// The checkout must be on the default branch (REQ-INT-004).
	def, err := t.DefaultBranch(ctx, c.Repo)
	if err != nil {
		return 0, fmt.Errorf("intake: reading the default branch: %w", err)
	}
	cur, _ := git(ctx, c.Repo, "symbolic-ref", "--short", "-q", "HEAD")
	if strings.TrimSpace(cur) != def {
		fmt.Fprintf(c.Log, "NOT STARTED: check out %s, the default branch, before intake\n", def)
		return NotStarted, nil
	}

	// Clean up as `gumbo clean --apply` does; what can't be removed never stops intake
	// (REQ-CLN-007).
	if c.Forge != nil {
		if _, err := clean.Run(ctx, clean.Config{Repo: c.Repo, Forge: c.Forge, Apply: true, OnlyRemoved: true, W: c.Log}); err != nil {
			fmt.Fprintf(c.Log, "couldn't clean up merged and closed dispatches: %v\n", err)
		}
	}

	if _, err := git(ctx, c.Repo, "fetch", "--quiet", "origin", def); err != nil {
		return 0, fmt.Errorf("intake: fetching %s: %w", def, err)
	}
	base, err := git(ctx, c.Repo, "rev-parse", "--verify", "refs/remotes/origin/"+def+"^{commit}")
	if err != nil {
		return 0, fmt.Errorf("intake: %w", err)
	}
	base = strings.TrimSpace(base)

	// Candidates, oldest created first (REQ-INT-001).
	issues, err := t.Open(ctx, c.Repo, c.Label)
	if err != nil {
		return 0, fmt.Errorf("intake: listing issues: %w", err)
	}
	sort.SliceStable(issues, func(i, j int) bool { return issues[i].CreatedAt.Before(issues[j].CreatedAt) })

	existing := map[string]bool{}
	if names, err := t.Labels(ctx, c.Repo); err == nil {
		for _, n := range names {
			existing[n] = true
		}
	}
	label := func(n int, name string) error {
		if !existing[name] { // REQ-INT-013
			info := labelInfo[name]
			if err := t.CreateLabel(ctx, c.Repo, name, info[0], info[1]); err != nil {
				return err
			}
			existing[name] = true
		}
		return t.AddLabel(ctx, c.Repo, n, name)
	}

	taken, failed := 0, 0
	for _, is := range issues {
		if taken >= c.Limit {
			break
		}
		if hasGumboLabel(is.Labels) {
			continue
		}
		// Approval must come from someone who can write (REQ-INT-002). Fail closed.
		who, err := t.Approver(ctx, c.Repo, is.Number, c.Label)
		perm := ""
		if err == nil && who != "" {
			perm, err = t.Permission(ctx, c.Repo, who)
		}
		if err != nil || who == "" || (perm != "admin" && perm != "maintain" && perm != "write") {
			why := fmt.Sprintf("approved by %s, who has %s permission", orUnknown(who), orUnknown(perm))
			if err != nil {
				why = "couldn't confirm who approved it: " + err.Error()
			}
			fmt.Fprintf(c.Log, "skipping #%d: %s; approval needs write, maintain or admin\n", is.Number, why)
			continue
		}

		taken++
		fmt.Fprintf(c.Log, "taking #%d: %s\n", is.Number, is.Title)
		if err := label(is.Number, Building); err != nil { // REQ-INT-005
			return 0, fmt.Errorf("intake: labelling #%d: %w", is.Number, err)
		}
		finish := func(final, comment string) error {
			if err := t.Comment(ctx, c.Repo, is.Number, comment); err != nil {
				return err
			}
			if final != "" {
				if err := label(is.Number, final); err != nil {
					return err
				}
			}
			return t.RemoveLabel(ctx, c.Repo, is.Number, Building)
		}

		// The spec the issue names, on the default branch (REQ-INT-006).
		spec := SpecPath(is.Body)
		if spec == "" || !atBase(ctx, c.Repo, base, spec) {
			failed++
			msg := fmt.Sprintf("Gumbo needs a spec to build: add a line `Spec: specs/<name>.md` to this issue, naming a spec on `%s`, then remove the `%s` label to try again.", def, Failed)
			if spec != "" {
				msg = fmt.Sprintf("Gumbo couldn't find `%s` on `%s`. Name a committed spec on a `Spec:` line, then remove the `%s` label to try again.", spec, def, Failed)
			}
			if err := finish(Failed, msg); err != nil {
				return 0, fmt.Errorf("intake: reporting on #%d: %w", is.Number, err)
			}
			continue
		}

		// Dispatch with --pr from origin's default branch, into it (REQ-INT-007, REQ-INT-008).
		dc := c.Template
		dc.Repo, dc.SpecPath, dc.Base, dc.PR, dc.PRBase, dc.Issue = c.Repo, spec, base, true, def, is.Number
		r, err := c.Dispatch(ctx, dc)
		if err != nil {
			finish(Failed, "Gumbo's dispatch broke before it could finish: "+err.Error())
			return 0, err
		}
		if r.Code == dispatch.NotStarted { // REQ-INT-010
			failed++
			if err := finish("", "Gumbo didn't start building this issue: "+r.Refused); err != nil {
				return 0, fmt.Errorf("intake: reporting on #%d: %w", is.Number, err)
			}
			break
		}
		final := Review // REQ-INT-009
		if r.Code != dispatch.Ready {
			final, failed = Failed, failed+1
		}
		if err := finish(final, Report(r)); err != nil {
			return 0, fmt.Errorf("intake: reporting on #%d: %w", is.Number, err)
		}
	}

	if taken == 0 {
		fmt.Fprintln(c.Log, "nothing to take")
	}
	if failed > 0 { // REQ-INT-012
		return NotOK, nil
	}
	return OK, nil
}

// Report is intake's comment on an issue after its dispatch. It names no local paths: issues
// are often public.
func Report(r *dispatch.Result) string {
	var b strings.Builder
	switch {
	case r.Code == dispatch.Ready && r.PR != "":
		fmt.Fprintf(&b, "Gumbo built this issue's spec. Pull request %s is ready for review.\n", r.PR)
	case r.PR != "":
		fmt.Fprintf(&b, "Gumbo built this issue's spec, but pull request %s isn't ready: it stays a draft.\n", r.PR)
	default:
		b.WriteString("Gumbo couldn't build this issue's spec, so no pull request was opened.\n")
	}
	if len(r.Guarded) > 0 {
		// REQ-TGD-012.
		fmt.Fprintf(&b, "\nThe change touches files that decide whether the checks pass, so a person needs to review it: %s.\n",
			"`"+strings.Join(r.Guarded, "`, `")+"`")
	}
	fmt.Fprintf(&b, "\nDispatch `%s`, branch `%s`:\n", r.RunID, r.Branch)
	for _, a := range r.Attempts {
		what := ""
		switch {
		case a.Task != "":
			what = " (" + a.Task + ")"
		case a.CIRound > 0:
			what = fmt.Sprintf(" (CI round %d)", a.CIRound)
		}
		line := fmt.Sprintf("- Attempt %d%s: %s", a.N, what, a.Status)
		if a.Problem != "" {
			line += ": " + a.Problem
		}
		b.WriteString(oneLine(line, 300) + "\n")
	}
	b.WriteString("\nRemove the `" + Failed + "` or `" + Review + "` label to let intake take this issue again.\n")
	return b.String()
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

func hasGumboLabel(labels []string) bool {
	for _, l := range labels {
		if strings.HasPrefix(l, "gumbo:") {
			return true
		}
	}
	return false
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func atBase(ctx context.Context, repo, base, path string) bool {
	if strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return false
	}
	kind, err := git(ctx, repo, "cat-file", "-t", base+":"+path)
	return err == nil && strings.TrimSpace(kind) == "blob" // a file, not a folder
}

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
