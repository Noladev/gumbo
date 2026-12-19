package dispatch

// Pull requests and CI rounds (SPEC-gumbo-dispatch-pr): with --pr, a ready dispatch pushes its
// branch, opens a draft pull request with the evidence as its description, waits for CI, sends
// failures back to the author at most MaxCIRounds times, and marks the pull request ready only
// when CI passes. Gumbo never merges, approves or closes (REQ-DPR-005).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// MaxCIRounds caps how often CI failures go back to the author (REQ-DPR-010).
const MaxCIRounds = 2

// CI check results, as gh groups them.
const (
	CIPass    = "pass"
	CIFail    = "fail"
	CIPending = "pending"
	CISkip    = "skipping"
	CICancel  = "cancel"
)

// CIIgnored is the result the evidence gives a check named by --ci-ignore (REQ-CIG-002).
const CIIgnored = "ignored"

// CICheck is one CI check on the pull request's head commit.
type CICheck struct {
	Name   string `json:"name"`
	Bucket string `json:"bucket"`
	Link   string `json:"link"`
}

// CIWait is one wait for CI after a push (REQ-DPR-013).
type CIWait struct {
	Round   int    // 0 after the first push, then the CI round that pushed
	Outcome string // passed, failed, no CI, timed out
	Checks  []CICheck
	Note    string
}

// Forge is the pull-request side: GitHub through the gh CLI, or a fake in tests.
type Forge interface {
	// LoggedIn says whether the forge can act for the person here.
	LoggedIn(ctx context.Context, dir string) error
	// Open opens a draft pull request and returns its URL.
	Open(ctx context.Context, dir, base, head, title, bodyFile string) (string, error)
	// Checks lists CI checks on the pull request, or none while its head isn't sha yet.
	Checks(ctx context.Context, dir, pr, sha string) ([]CICheck, error)
	// FailedLog returns the failed steps' log for a check, if the forge has one.
	FailedLog(ctx context.Context, dir string, c CICheck) (string, error)
	SetBody(ctx context.Context, dir, pr, bodyFile string) error
	MarkReady(ctx context.Context, dir, pr string) error
}

// prSetup refuses a --pr dispatch that can't open a pull request (REQ-DPR-001, REQ-DPR-002),
// and returns the branch the pull request goes into.
func prSetup(ctx context.Context, c Config) (string, string) {
	if c.Forge == nil {
		return "", "no forge configured for --pr"
	}
	if _, err := git(ctx, c.Repo, "remote", "get-url", "origin"); err != nil {
		return "", "--pr needs an origin remote to push to"
	}
	if err := c.Forge.LoggedIn(ctx, c.Repo); err != nil {
		return "", "--pr needs gh installed and logged in: " + err.Error()
	}
	if c.PRBase != "" {
		return c.PRBase, ""
	}
	if c.Base != "" {
		if _, err := git(ctx, c.Repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+c.Base); err == nil {
			return c.Base, ""
		}
	}
	if b, err := git(ctx, c.Repo, "symbolic-ref", "--short", "-q", "HEAD"); err == nil && len(bytes.TrimSpace(b)) > 0 {
		return strings.TrimSpace(string(b)), ""
	}
	return "", "--pr needs a branch for the pull request to go into: give --base a local branch, or check one out"
}

// publish pushes, opens the pull request and runs the CI loop. It returns the exit status.
func publish(ctx context.Context, c Config, r *Result, spec string, checks []string) (int, error) {
	fail := func(note string) (int, error) {
		r.Notices = append(r.Notices, note)
		return NotReady, nil
	}
	sha, err := push(ctx, r)
	if err != nil {
		return fail("pushing the branch failed: " + err.Error())
	}
	if err := writeEvidence(c, r); err != nil {
		return 0, err
	}
	title := "gumbo dispatch: build " + strings.TrimPrefix(c.SpecPath, "./")
	pr, err := c.Forge.Open(ctx, r.Worktree, r.PRBase, r.Branch, title, r.Evidence)
	if err != nil {
		return fail("opening the pull request failed: " + err.Error())
	}
	r.PR = pr
	r.events.emit(Event{Kind: EventPullRequest, PR: pr})
	fmt.Fprintf(c.Log, "pull request (draft): %s\n", pr)
	if len(r.Guarded) > 0 {
		return NotReady, nil // a person reviews it as a draft, with no CI rounds (REQ-TGD-006)
	}

	for round := 0; ; round++ {
		r.events.emit(Event{Kind: EventCIWaitStart, Push: round + 1})
		w := waitCI(ctx, c, r, round, sha)
		r.events.emit(Event{Kind: EventCIWaitEnd, Push: round + 1, Outcome: w.Outcome})
		r.CI = append(r.CI, w)
		fmt.Fprintf(c.Log, "CI after push %d: %s\n", round+1, w.Outcome)
		switch {
		case w.Outcome == "passed" || w.Outcome == "no CI":
			if err := c.Forge.MarkReady(ctx, r.Worktree, pr); err != nil {
				return fail("marking the pull request ready failed: " + err.Error())
			}
			r.PRReady = true
			return Ready, nil
		case w.Outcome == "timed out" || round == MaxCIRounds:
			return NotReady, nil
		}

		// A CI round (REQ-DPR-009), handled like a dispatch attempt but never retried.
		a := attempt(ctx, c, r, len(r.Attempts)+1, spec, checks, ciFeedback(ctx, c, r, w, round+1), unit{base: r.Base, ciRound: round + 1})
		r.Attempts = append(r.Attempts, a)
		if err := saveRecords(r.RunDir, a); err != nil {
			return 0, err
		}
		fmt.Fprintf(c.Log, "CI round %d: %s %s\n", round+1, a.Status, a.Problem)
		if a.Status != "approved" {
			return NotReady, nil
		}
		if sha, err = push(ctx, r); err != nil {
			return fail("pushing CI round " + fmt.Sprint(round+1) + " failed: " + err.Error())
		}
		if !guardOK(ctx, r) {
			return NotReady, nil // the round touched a guarded file (REQ-TGD-007)
		}
		if err := writeEvidence(c, r); err == nil {
			if err := c.Forge.SetBody(ctx, r.Worktree, pr, r.Evidence); err != nil {
				r.Notices = append(r.Notices, "updating the pull request's description failed: "+err.Error())
			}
		}
	}
}

// push sends the dispatch's own branch to origin, never forcing (REQ-DPR-004), and returns
// the commit it pushed.
func push(ctx context.Context, r *Result) (string, error) {
	ref := "refs/heads/" + r.Branch
	if _, err := git(ctx, r.Worktree, "push", "--quiet", "origin", ref+":"+ref); err != nil {
		return "", err
	}
	sha, err := git(ctx, r.Worktree, "rev-parse", "HEAD")
	return strings.TrimSpace(string(sha)), err
}

// waitCI waits for the pull request's checks on sha to finish (REQ-DPR-006, REQ-DPR-007).
// A failure ends the wait at once, but a pass waits out the grace period, since checks
// such as review bots can register after the others have finished (REQ-DPR-015).
func waitCI(ctx context.Context, c Config, r *Result, round int, sha string) *CIWait {
	w := &CIWait{Round: round}
	start := time.Now()
	counted := 0 // the checks in w.Checks that aren't ignored
	for {
		cs, err := c.Forge.Checks(ctx, r.Worktree, r.PR, sha)
		elapsed := time.Since(start)
		if err != nil {
			w.Note = "last error reading checks: " + err.Error()
		} else {
			// Ignored checks stay in the list, for the evidence, but decide nothing
			// (REQ-CIG-001, REQ-CIG-002).
			counted = 0
			for i := range cs {
				if ignored(c.CIIgnore, cs[i].Name) {
					cs[i].Bucket = CIIgnored
				} else {
					counted++
				}
			}
			w.Checks, w.Note = cs, ""
			if counted > 0 && !anyBucket(cs, CIPending) {
				// Strict: only pass and skipping count as passing.
				passed := true
				for _, ch := range cs {
					if ch.Bucket != CIPass && ch.Bucket != CISkip && ch.Bucket != CIIgnored {
						passed = false
					}
				}
				if !passed {
					w.Outcome = "failed"
					return w
				}
				if elapsed >= c.CIGrace {
					w.Outcome = "passed"
					return w
				}
			}
		}
		switch {
		// Only ignored checks is no CI too (REQ-CIG-003).
		case counted == 0 && err == nil && elapsed >= c.CIGrace:
			w.Outcome = "no CI"
			return w
		case elapsed >= time.Duration(c.CIMinutes)*time.Minute:
			w.Outcome = "timed out"
			return w
		}
		select {
		case <-ctx.Done():
			w.Outcome = "timed out"
			return w
		case <-time.After(c.CIPoll):
		}
	}
}

// ParseCIIgnore reads --ci-ignore: check names separated by commas (REQ-CIG-001).
func ParseCIIgnore(s string) []string {
	var names []string
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	return names
}

// ignored says whether name is exactly one of the names to ignore.
func ignored(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

func anyBucket(cs []CICheck, bucket string) bool {
	for _, c := range cs {
		if c.Bucket == bucket {
			return true
		}
	}
	return false
}

// ciFeedback tells the author which CI checks failed and how each log ends.
func ciFeedback(ctx context.Context, c Config, r *Result, w *CIWait, round int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Your change is pushed, and CI failed on its pull request. This is CI round %d of %d, with no retry. Your earlier work is committed on this branch; fix what CI reports.\n", round, MaxCIRounds)
	for _, ch := range w.Checks {
		if ch.Bucket == CIPass || ch.Bucket == CISkip || ch.Bucket == CIIgnored {
			continue
		}
		log, err := c.Forge.FailedLog(ctx, r.Worktree, ch)
		if err != nil || strings.TrimSpace(log) == "" {
			log = "(no log available; see " + ch.Link + ")"
		}
		if len(log) > maxOutput {
			log = "[start cut]\n" + log[len(log)-maxOutput:]
		}
		fmt.Fprintf(&b, "\nCI check `%s` %s:\n%s\n", ch.Name, ch.Bucket, strings.TrimSpace(log))
	}
	return b.String()
}

// GitHub is the Forge for github.com, through the person's own gh login.
type GitHub struct{}

func (g GitHub) gh(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("gh %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (g GitHub) LoggedIn(ctx context.Context, dir string) error {
	_, err := g.gh(ctx, dir, "auth", "status")
	return err
}

func (g GitHub) Open(ctx context.Context, dir, base, head, title, bodyFile string) (string, error) {
	out, err := g.gh(ctx, dir, "pr", "create", "--draft", "--base", base, "--head", head, "--title", title, "--body-file", bodyFile)
	if err != nil {
		return "", err
	}
	lines := strings.Fields(string(out))
	if len(lines) == 0 {
		return "", errors.New("gh pr create printed no URL")
	}
	return lines[len(lines)-1], nil
}

func (g GitHub) Checks(ctx context.Context, dir, pr, sha string) ([]CICheck, error) {
	head, err := g.gh(ctx, dir, "pr", "view", pr, "--json", "headRefOid", "--jq", ".headRefOid")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(head)) != sha {
		return nil, nil // GitHub hasn't seen the push yet
	}
	// gh exits 8 while checks are pending and 1 when one failed; the JSON is still printed.
	out, err := g.gh(ctx, dir, "pr", "checks", pr, "--json", "name,bucket,link")
	if err != nil && strings.Contains(err.Error(), "no checks reported") {
		return nil, nil
	}
	return ParseChecksJSON(out, err)
}

// ParseChecksJSON reads gh pr checks --json output, which gh prints even when it exits non-zero.
func ParseChecksJSON(out []byte, runErr error) ([]CICheck, error) {
	var cs []CICheck
	if err := json.Unmarshal(bytes.TrimSpace(out), &cs); err != nil {
		if runErr != nil {
			return nil, runErr
		}
		return nil, fmt.Errorf("reading gh pr checks: %w", err)
	}
	return cs, nil
}

var jobID = regexp.MustCompile(`/actions/runs/\d+/job/(\d+)`)

// JobID finds the Actions job in a check's link, or "" for a check that isn't an Actions job.
func JobID(link string) string {
	if m := jobID.FindStringSubmatch(link); m != nil {
		return m[1]
	}
	return ""
}

func (g GitHub) FailedLog(ctx context.Context, dir string, c CICheck) (string, error) {
	job := JobID(c.Link)
	if job == "" {
		return "", errors.New("not a GitHub Actions job")
	}
	out, err := g.gh(ctx, dir, "run", "view", "--job", job, "--log-failed")
	return string(out), err
}

func (g GitHub) SetBody(ctx context.Context, dir, pr, bodyFile string) error {
	_, err := g.gh(ctx, dir, "pr", "edit", pr, "--body-file", bodyFile)
	return err
}

func (g GitHub) MarkReady(ctx context.Context, dir, pr string) error {
	_, err := g.gh(ctx, dir, "pr", "ready", pr)
	return err
}

func writeEvidence(c Config, r *Result) error {
	if r.Evidence == "" {
		r.Evidence = r.RunDir + string(os.PathSeparator) + "evidence.md"
	}
	return os.WriteFile(r.Evidence, []byte(Evidence(c, r)), 0o644)
}
