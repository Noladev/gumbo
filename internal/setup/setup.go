// Package setup gives a repository one ruleset on its default branch, built from published
// guidance (SPEC-gumbo-setup): no deletion or force push, a pull request with review, linear
// history and passing checks. It also plans safe repository settings (SPEC-gumbo-setup-settings,
// settings.go). It plans first, changes nothing without Apply, and never loosens a rule or
// setting that is already stricter.
package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
)

// Name is the name of the ruleset Gumbo plans.
const Name = "gumbo"

// DefaultBranch is the ruleset condition GitHub uses for "the default branch".
const DefaultBranch = "~DEFAULT_BRANCH"

// AdminRole is the actor id of the repository admin role in a ruleset's bypass list.
const AdminRole = 5

// Repo is what the forge says about the repository.
type Repo struct {
	Name            string // owner/name
	Private         bool
	DefaultBranch   string
	RulesetsOffered bool // false when a private repository's plan has no rulesets
}

// Ruleset is a branch ruleset, with the rules Gumbo plans in fields of their own and every
// other rule kept as the forge gave it.
type Ruleset struct {
	ID             int // 0 until the forge has it
	Name           string
	Enforcement    string // active, evaluate or disabled
	Include        []string
	Exclude        []string
	Deletion       bool
	NonFastForward bool
	LinearHistory  bool
	PullRequest    *PullRequest
	Checks         *Checks
	Bypass         []Bypass
	Other          []json.RawMessage // rules Gumbo doesn't plan; kept as they are
}

// PullRequest is the rule that requires a pull request before merging.
type PullRequest struct {
	Approvals        int
	DismissStale     bool
	LastPushApproval bool
	ThreadResolution bool
	CodeOwnerReview  bool
	Extra            map[string]json.RawMessage // parameters Gumbo doesn't plan
}

// Checks is the rule that requires status checks to pass.
type Checks struct {
	Strict   bool // the branch must be up to date
	Contexts []Check
	Extra    map[string]json.RawMessage
}

// Check is one required status check.
type Check struct {
	Context       string `json:"context"`
	IntegrationID *int   `json:"integration_id,omitempty"`
}

// Bypass lets an actor bypass the ruleset; Mode "pull_request" only by merging a pull request.
type Bypass struct {
	ActorID   *int   `json:"actor_id"`
	ActorType string `json:"actor_type"`
	Mode      string `json:"bypass_mode"`
}

func (r Ruleset) clone() Ruleset {
	c := r
	c.Include = slices.Clone(r.Include)
	c.Exclude = slices.Clone(r.Exclude)
	c.Bypass = slices.Clone(r.Bypass)
	c.Other = slices.Clone(r.Other)
	if r.PullRequest != nil {
		p := *r.PullRequest
		c.PullRequest = &p
	}
	if r.Checks != nil {
		k := *r.Checks
		k.Contexts = slices.Clone(r.Checks.Contexts)
		c.Checks = &k
	}
	return c
}

// targetsDefault reports whether the ruleset applies to the default branch.
func (r Ruleset) targetsDefault(branch string) bool {
	for _, inc := range r.Include {
		if inc == DefaultBranch || inc == "~ALL" || inc == "refs/heads/"+branch {
			return true
		}
	}
	return false
}

// Forge reads and writes a repository's rulesets: GitHub through gh, or a fake in tests.
type Forge interface {
	Repo(ctx context.Context, dir string) (Repo, error)
	// Writers returns everyone with write access or more.
	Writers(ctx context.Context, dir string) ([]string, error)
	// PullRequests returns the head commit of each of the most recently updated pull requests,
	// open or closed, into the branch: at most limit of them, the most recently updated first.
	PullRequests(ctx context.Context, dir, base string, limit int) ([]string, error)
	// CommitChecks returns every check run and commit status that reported on the commit, whatever
	// its result.
	CommitChecks(ctx context.Context, dir, sha string) ([]Reported, error)
	// Rulesets returns the repository's own branch rulesets, with their rules.
	Rulesets(ctx context.Context, dir string) ([]Ruleset, error)
	// SaveRuleset creates the ruleset when its ID is 0, or replaces it, and returns its ID.
	SaveRuleset(ctx context.Context, dir string, r Ruleset) (int, error)
	// Settings returns the repository's settings beyond its rulesets.
	Settings(ctx context.Context, dir string) (Settings, error)
	// ChangeSetting makes one setting change, which only moves a setting towards its safe value.
	ChangeSetting(ctx context.Context, dir string, k Setting) error
}

// Change is one planned change to the ruleset; each is one call to the forge.
type Change struct {
	Summary string
	apply   func(*Ruleset)
}

// Plan is what setup would do.
type Plan struct {
	NoRuleset string   // why no ruleset is planned, if none is
	Start     Ruleset  // the ruleset before the changes
	Changes   []Change // in the order they are made
	Kept      []string // stricter rules setup keeps (REQ-SET-009)
	Notes     []string
}

// Final returns the ruleset as it is after every change.
func (p Plan) Final() Ruleset {
	r := p.Start.clone()
	for _, c := range p.Changes {
		c.apply(&r)
	}
	return r
}

// PullRequestsLooked is how many of the most recently updated pull requests setup looks at for
// the checks to require (REQ-SET-006).
const PullRequestsLooked = 30

// ActionsApp is the slug of the GitHub Actions app, whose check runs are CI's.
const ActionsApp = "github-actions"

// Reported is one check that reported on a commit: a check run, with the slug of the app that
// created it, or a commit status.
type Reported struct {
	Name   string
	App    string // the app that created the check run; empty for a commit status
	Status bool   // a commit status, which CI services post
}

// CI reports whether the check is CI's: a GitHub Actions check run or a commit status. Other apps'
// check runs, such as a review bot's, don't always finish, so setup never requires them.
func (r Reported) CI() bool { return r.Status || r.App == ActionsApp }

// PullRequestChecks says which checks setup requires and which it leaves to a person.
type PullRequestChecks struct {
	Required []string   // CI's checks, sorted
	Others   []Reported // other apps' check runs on the same head commit, sorted by name and app
}

// FindChecks reads the checks on the head commit of the most recently updated pull request into
// the branch that has any of CI's checks, among its PullRequestsLooked most recently updated ones.
// Checks come from a pull request, not the branch itself, because a job that runs only on pushes
// to the branch never reports on a pull request, and requiring it would block every merge
// (REQ-SET-006, REQ-SET-012). Other apps' check runs on that commit, or on the latest pull
// request's when no CI check reported, are named but not required (REQ-SET-013).
func FindChecks(ctx context.Context, f Forge, dir, branch string) (PullRequestChecks, error) {
	var found PullRequestChecks
	heads, err := f.PullRequests(ctx, dir, branch, PullRequestsLooked)
	if err != nil {
		return found, fmt.Errorf("listing pull requests into %s: %w", branch, err)
	}
	if len(heads) > PullRequestsLooked {
		heads = heads[:PullRequestsLooked]
	}
	first := true
	for _, sha := range heads {
		if sha = strings.TrimSpace(sha); sha == "" {
			continue
		}
		reported, err := f.CommitChecks(ctx, dir, sha)
		if err != nil {
			return found, fmt.Errorf("listing checks on commit %s: %w", sha, err)
		}
		var ci []string
		var others []Reported
		for _, r := range reported {
			r.Name = strings.TrimSpace(r.Name)
			switch {
			case r.Name == "":
			case r.CI():
				ci = append(ci, r.Name)
			default:
				others = append(others, r)
			}
		}
		others = sortedReported(others)
		if first {
			found.Others = others
			first = false
		}
		if ci = sortedUnique(ci); len(ci) > 0 {
			return PullRequestChecks{Required: ci, Others: others}, nil
		}
	}
	return found, nil
}

func sortedReported(rs []Reported) []Reported {
	out := slices.Clone(rs)
	slices.SortFunc(out, func(a, b Reported) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.App, b.App)
	})
	return slices.CompactFunc(out, func(a, b Reported) bool { return a.Name == b.Name && a.App == b.App })
}

// MakePlan plans the gumbo ruleset for a repository from its writers, the checks that reported
// on a recent pull request into its default branch and its existing rulesets.
func MakePlan(repo Repo, writers []string, found PullRequestChecks, rulesets []Ruleset) Plan {
	var p Plan
	if repo.Private && !repo.RulesetsOffered { // REQ-SET-010
		p.NoRuleset = "no ruleset planned: " + repo.Name + " is private and its plan doesn't offer rulesets; " +
			"branch rules need a paid plan or a public repository"
		return p
	}
	branch := repo.DefaultBranch
	add := func(summary string, apply func(*Ruleset)) {
		p.Changes = append(p.Changes, Change{Summary: summary, apply: apply})
	}

	var existing *Ruleset
	for i := range rulesets {
		if rulesets[i].Name == Name {
			existing = &rulesets[i]
		}
	}
	if existing == nil {
		p.Start = Ruleset{Name: Name, Enforcement: "active", Include: []string{DefaultBranch}}
		add("create ruleset "+Name+", enforced on the default branch ("+branch+")", func(*Ruleset) {})
	} else {
		p.Start = existing.clone()
		if p.Start.Enforcement != "active" {
			add("enforce ruleset "+Name+" (it was "+p.Start.Enforcement+")", func(r *Ruleset) { r.Enforcement = "active" })
		}
		if !p.Start.targetsDefault(branch) {
			add("apply ruleset "+Name+" to the default branch ("+branch+")", func(r *Ruleset) {
				r.Include = append(r.Include, DefaultBranch)
			})
		}
	}
	cur := p.Start

	// REQ-SET-003
	if !cur.Deletion {
		add("block deleting "+branch, func(r *Ruleset) { r.Deletion = true })
	}
	if !cur.NonFastForward {
		add("block force pushes to "+branch, func(r *Ruleset) { r.NonFastForward = true })
	}
	// REQ-SET-005
	if !cur.LinearHistory {
		add("require linear history on "+branch, func(r *Ruleset) { r.LinearHistory = true })
	}

	// REQ-SET-008: the bypass comes before the approval, so a stop part way never leaves a
	// single owner unable to merge.
	team := len(writers) >= 2
	if !team {
		hasAdmin := slices.ContainsFunc(cur.Bypass, func(b Bypass) bool {
			return b.ActorType == "RepositoryRole" && b.ActorID != nil && *b.ActorID == AdminRole
		})
		if !hasAdmin {
			add("let the repository admin role bypass the pull request rule, for pull requests only", func(r *Ruleset) {
				id := AdminRole
				r.Bypass = append(r.Bypass, Bypass{ActorID: &id, ActorType: "RepositoryRole", Mode: "pull_request"})
			})
		}
		p.Notes = append(p.Notes, "only one person has write access, and GitHub doesn't let a pull request's author approve it, "+
			"so the repository admin role may bypass the approval, for pull requests only; "+
			"OpenSSF Scorecard's Branch-Protection check counts this bypass against the repository")
	}

	// REQ-SET-004, REQ-SET-007
	pr := cur.PullRequest
	if pr == nil {
		add("require a pull request before merging into "+branch, func(r *Ruleset) { r.PullRequest = &PullRequest{} })
		pr = &PullRequest{}
	}
	switch {
	case pr.Approvals < 1:
		add("require 1 approval", func(r *Ruleset) { r.PullRequest.Approvals = 1 })
	case pr.Approvals > 1:
		p.Kept = append(p.Kept, fmt.Sprintf("ruleset %s already requires %d approvals, more than the 1 Gumbo plans; they stay", Name, pr.Approvals))
	}
	if !pr.DismissStale {
		add("dismiss approvals when new commits are pushed", func(r *Ruleset) { r.PullRequest.DismissStale = true })
	}
	if team && !pr.LastPushApproval {
		add("require the approval of someone other than the last pusher", func(r *Ruleset) { r.PullRequest.LastPushApproval = true })
	}
	if !team && pr.LastPushApproval {
		p.Kept = append(p.Kept, "ruleset "+Name+" already requires the approval of someone other than the last pusher; it stays")
	}
	if !pr.ThreadResolution {
		add("require review conversations to be resolved", func(r *Ruleset) { r.PullRequest.ThreadResolution = true })
	}
	if pr.CodeOwnerReview {
		p.Kept = append(p.Kept, "ruleset "+Name+" already requires code owner review; it stays")
	}

	// REQ-SET-006, REQ-SET-012
	checks := sortedUnique(found.Required)
	if len(checks) == 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("no GitHub Actions check run and no commit status reported on the head commit of "+
			"any of the %d most recently updated pull requests into %s, so the ruleset requires no check; checks can be "+
			"required once CI has run on a pull request (run gumbo setup again then)", PullRequestsLooked, branch))
	} else {
		if cur.Checks == nil {
			add("require status checks to pass, with the branch up to date: "+strings.Join(checks, ", "), func(r *Ruleset) {
				r.Checks = &Checks{Strict: true}
				for _, c := range checks {
					r.Checks.Contexts = append(r.Checks.Contexts, Check{Context: c})
				}
			})
		} else {
			if !cur.Checks.Strict {
				add("require the branch to be up to date before merging", func(r *Ruleset) { r.Checks.Strict = true })
			}
			for _, c := range checks {
				if !slices.ContainsFunc(cur.Checks.Contexts, func(k Check) bool { return k.Context == c }) {
					add("require check "+c+" to pass", func(r *Ruleset) { r.Checks.Contexts = append(r.Checks.Contexts, Check{Context: c}) })
				}
			}
		}
	}

	// REQ-SET-013
	for _, o := range sortedReported(found.Others) {
		p.Notes = append(p.Notes, fmt.Sprintf("check %s, from the %s app, is not required: Gumbo requires only CI's checks "+
			"(GitHub Actions check runs and commit statuses); a person can require it by hand", o.Name, o.App))
	}

	// Stricter rules in the repository's other rulesets stay, since setup never touches them.
	for _, o := range rulesets {
		if o.Name == Name || o.Enforcement != "active" || !o.targetsDefault(branch) || o.PullRequest == nil {
			continue
		}
		if o.PullRequest.Approvals > 1 {
			p.Kept = append(p.Kept, fmt.Sprintf("ruleset %s requires %d approvals, more than the 1 Gumbo plans; it stays", o.Name, o.PullRequest.Approvals))
		}
	}
	return p
}

func sortedUnique(names []string) []string {
	var out []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// Config is one setup run.
type Config struct {
	Repo  string // the repository's directory; the forge is asked about it
	Forge Forge
	Apply bool
	W     io.Writer
}

// Run plans the ruleset and the repository's settings and prints the plan, or with Apply makes
// each change and prints it. It returns 0, or 1 when the forge refused a change (REQ-SET-011).
func Run(ctx context.Context, c Config) (int, error) {
	repo, err := c.Forge.Repo(ctx, c.Repo)
	if err != nil {
		return 0, fmt.Errorf("setup: reading the repository: %w", err)
	}
	var plan Plan
	if repo.Private && !repo.RulesetsOffered {
		plan = MakePlan(repo, nil, PullRequestChecks{}, nil)
	} else {
		writers, err := c.Forge.Writers(ctx, c.Repo)
		if err != nil {
			return 0, fmt.Errorf("setup: listing people with write access: %w", err)
		}
		found, err := FindChecks(ctx, c.Forge, c.Repo, repo.DefaultBranch)
		if err != nil {
			return 0, fmt.Errorf("setup: %w", err)
		}
		rulesets, err := c.Forge.Rulesets(ctx, c.Repo)
		if err != nil {
			return 0, fmt.Errorf("setup: reading rulesets: %w", err)
		}
		plan = MakePlan(repo, writers, found, rulesets)
	}
	settings, err := c.Forge.Settings(ctx, c.Repo)
	if err != nil {
		return 0, fmt.Errorf("setup: reading repository settings: %w", err)
	}
	sp := MakeSettingsPlan(repo, settings)

	w := c.W
	fmt.Fprintf(w, "gumbo setup: %s, default branch %s\n", repo.Name, repo.DefaultBranch)
	if plan.NoRuleset != "" {
		fmt.Fprintln(w, plan.NoRuleset)
	} else {
		for _, k := range plan.Kept {
			fmt.Fprintln(w, "kept:", k)
		}
		for _, n := range plan.Notes {
			fmt.Fprintln(w, "note:", n)
		}
		if len(plan.Changes) == 0 {
			fmt.Fprintln(w, "ruleset "+Name+" is already in place; nothing to change")
		}
	}
	// REQ-SST-014, REQ-SST-015, REQ-SST-012
	for _, s := range sp.InPlace {
		fmt.Fprintln(w, "in place:", s)
	}
	for _, n := range sp.Notes {
		fmt.Fprintln(w, "note:", n)
	}
	for _, n := range sp.NotSetUp {
		fmt.Fprintln(w, "not set up:", n)
	}
	if len(sp.Changes) == 0 {
		fmt.Fprintln(w, "repository settings are already in place; nothing to change")
	}
	if len(plan.Changes) == 0 && len(sp.Changes) == 0 {
		return 0, nil
	}

	if !c.Apply { // REQ-SET-001, REQ-SST-010
		if len(plan.Changes) > 0 {
			fmt.Fprintf(w, "planned changes to ruleset %s:\n", Name)
			for _, ch := range plan.Changes {
				fmt.Fprintln(w, "  -", ch.Summary)
			}
		}
		if len(sp.Changes) > 0 {
			fmt.Fprintln(w, "planned changes to repository settings:")
			for _, ch := range sp.Changes {
				fmt.Fprintln(w, "  -", ch.Summary)
			}
		}
		fmt.Fprintln(w, "nothing changed; run `gumbo setup --apply` to make these changes")
		return 0, nil
	}

	// REQ-SET-002, REQ-SET-011, REQ-SST-009: every change, ruleset first, stopping at a refusal.
	notMade := func(from int) {
		for i, ch := range plan.Changes {
			if i >= from {
				fmt.Fprintln(w, "not made:", ch.Summary)
			}
		}
		for i, ch := range sp.Changes {
			if len(plan.Changes)+i >= from {
				fmt.Fprintln(w, "not made:", ch.Summary)
			}
		}
	}
	state := plan.Start.clone()
	for i, ch := range plan.Changes {
		next := state.clone()
		ch.apply(&next)
		id, err := c.Forge.SaveRuleset(ctx, c.Repo, next)
		if err != nil {
			fmt.Fprintf(w, "refused: %s: %v\n", ch.Summary, err)
			notMade(i + 1)
			return 1, nil
		}
		next.ID = id
		state = next
		fmt.Fprintln(w, "made:", ch.Summary)
	}
	for i, ch := range sp.Changes {
		if err := c.Forge.ChangeSetting(ctx, c.Repo, ch.Key); err != nil {
			fmt.Fprintf(w, "refused: %s: %v\n", ch.Summary, err)
			notMade(len(plan.Changes) + i + 1)
			return 1, nil
		}
		fmt.Fprintln(w, "made:", ch.Summary)
	}
	return 0, nil
}
