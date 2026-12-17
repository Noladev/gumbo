package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// fakeForge keeps one repository's rulesets in memory and can refuse a save.
type fakeForge struct {
	repo    Repo
	writers []string
	// checks are GitHub Actions check runs on the head commit of the one pull request into the
	// default branch, unless pulls is set: then pulls are the pull requests' head commits, most
	// recently updated first, and commits holds the checks that reported on each commit, pull
	// request or not.
	checks   []string
	pulls    []string
	commits  map[string][]Reported
	looked   []string // commits whose checks were read, in order
	rulesets []Ruleset
	refuse   int // refuse the nth save (1-based); 0 refuses none
	saves    int
	nextID   int
	settings Settings
	changed  []Setting // setting changes made, in order
}

func (f *fakeForge) Settings(context.Context, string) (Settings, error) { return f.settings, nil }
func (f *fakeForge) ChangeSetting(_ context.Context, _ string, k Setting) error {
	f.changed = append(f.changed, k)
	f.settings.Apply(k)
	return nil
}

func (f *fakeForge) Repo(context.Context, string) (Repo, error)        { return f.repo, nil }
func (f *fakeForge) Writers(context.Context, string) ([]string, error) { return f.writers, nil }
func (f *fakeForge) PullRequests(_ context.Context, _, base string, limit int) ([]string, error) {
	if base != f.repo.DefaultBranch {
		return nil, fmt.Errorf("pull requests into %s, not the default branch", base)
	}
	heads := f.pulls
	if heads == nil && f.checks != nil {
		heads = []string{"pr-head"}
	}
	return heads[:min(limit, len(heads))], nil
}
func (f *fakeForge) CommitChecks(_ context.Context, _, sha string) ([]Reported, error) {
	f.looked = append(f.looked, sha)
	if f.pulls == nil && sha == "pr-head" {
		return actions(f.checks...), nil
	}
	return f.commits[sha], nil
}

// actions returns GitHub Actions check runs with the names.
func actions(names ...string) []Reported {
	var out []Reported
	for _, n := range names {
		out = append(out, Reported{Name: n, App: ActionsApp})
	}
	return out
}
func (f *fakeForge) Rulesets(context.Context, string) ([]Ruleset, error) {
	var out []Ruleset
	for _, r := range f.rulesets {
		out = append(out, r.clone())
	}
	return out, nil
}
func (f *fakeForge) SaveRuleset(_ context.Context, _ string, r Ruleset) (int, error) {
	f.saves++
	if f.saves == f.refuse {
		return 0, fmt.Errorf("Validation Failed (HTTP 422)")
	}
	// Every save goes through GitHub's JSON, as it would on the forge.
	data, err := EncodeRuleset(r)
	if err != nil {
		return 0, err
	}
	saved, err := DecodeRuleset(data)
	if err != nil {
		return 0, err
	}
	if r.ID == 0 {
		f.nextID++
		saved.ID = f.nextID
		f.rulesets = append(f.rulesets, saved)
		return saved.ID, nil
	}
	for i := range f.rulesets {
		if f.rulesets[i].ID == r.ID {
			saved.ID = r.ID
			f.rulesets[i] = saved
			return r.ID, nil
		}
	}
	return 0, fmt.Errorf("Not Found (HTTP 404)")
}

func (f *fakeForge) gumbo(t *testing.T) Ruleset {
	t.Helper()
	for _, r := range f.rulesets {
		if r.Name == Name {
			return r
		}
	}
	t.Fatal("no ruleset named gumbo")
	return Ruleset{}
}

func run(t *testing.T, f *fakeForge, apply bool) (string, int) {
	t.Helper()
	var out bytes.Buffer
	code, err := Run(context.Background(), Config{Repo: ".", Forge: f, Apply: apply, W: &out})
	if err != nil {
		t.Fatal(err)
	}
	return out.String(), code
}

func publicRepo() Repo {
	return Repo{Name: "example/factory", DefaultBranch: "main", RulesetsOffered: true}
}

func contains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

// SPEC-gumbo-setup SCN-001.
// covers REQ-SET-001, REQ-SET-002, REQ-SET-003, REQ-SET-004, REQ-SET-005, REQ-SET-006, REQ-SET-007
func TestSetupNewTeamRepository(t *testing.T) {
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}, checks: []string{"test"}}

	out, code := run(t, f, false)
	if code != 0 || f.saves != 0 || len(f.rulesets) != 0 {
		t.Fatalf("a plan changed something: code %d, %d saves\n%s", code, f.saves, out)
	}
	steps := []string{
		"create ruleset gumbo, enforced on the default branch (main)",
		"block deleting main",
		"block force pushes to main",
		"require linear history on main",
		"require a pull request before merging into main",
		"require 1 approval",
		"dismiss approvals when new commits are pushed",
		"require the approval of someone other than the last pusher",
		"require review conversations to be resolved",
		"require status checks to pass, with the branch up to date: test",
	}
	for _, s := range steps {
		contains(t, out, "  - "+s)
	}
	contains(t, out, "nothing changed")
	if strings.Contains(out, "bypass") {
		t.Errorf("a team repository got a bypass:\n%s", out)
	}

	out, code = run(t, f, true)
	if code != 0 {
		t.Fatalf("apply exited %d:\n%s", code, out)
	}
	for _, s := range steps {
		contains(t, out, "made: "+s)
	}
	if f.saves != len(steps) {
		t.Errorf("%d saves, want one per change (%d)", f.saves, len(steps))
	}
	r := f.gumbo(t)
	if r.Enforcement != "active" || !slices.Equal(r.Include, []string{DefaultBranch}) {
		t.Errorf("ruleset targets %v, enforcement %q", r.Include, r.Enforcement)
	}
	if !r.Deletion || !r.NonFastForward || !r.LinearHistory {
		t.Errorf("deletion %v, force push %v, linear %v; want all blocked", r.Deletion, r.NonFastForward, r.LinearHistory)
	}
	pr := r.PullRequest
	if pr == nil || pr.Approvals != 1 || !pr.DismissStale || !pr.LastPushApproval || !pr.ThreadResolution {
		t.Errorf("pull request rule %+v", pr)
	}
	if r.Checks == nil || !r.Checks.Strict || len(r.Checks.Contexts) != 1 || r.Checks.Contexts[0].Context != "test" {
		t.Errorf("checks rule %+v", r.Checks)
	}
	if len(r.Bypass) != 0 {
		t.Errorf("bypass %+v, want none", r.Bypass)
	}

	// Run again: nothing left to change.
	out, _ = run(t, f, false)
	contains(t, out, "already in place")
}

// SPEC-gumbo-setup SCN-002.
// covers REQ-SET-008
func TestSetupOneOwner(t *testing.T) {
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana"}, checks: []string{"test"}}
	out, _ := run(t, f, false)
	contains(t, out,
		"  - require 1 approval",
		"  - let the repository admin role bypass the pull request rule, for pull requests only",
		"Scorecard's Branch-Protection check counts this bypass against the repository")
	if strings.Contains(out, "last pusher") {
		t.Errorf("a single owner was asked for another person's approval:\n%s", out)
	}
	// The bypass comes before the approval, so a stop part way never blocks every merge.
	if strings.Index(out, "bypass the pull request rule") > strings.Index(out, "require 1 approval") {
		t.Errorf("the approval is planned before the bypass:\n%s", out)
	}

	if _, code := run(t, f, true); code != 0 {
		t.Fatalf("apply exited %d", code)
	}
	r := f.gumbo(t)
	if len(r.Bypass) != 1 || r.Bypass[0].ActorType != "RepositoryRole" || *r.Bypass[0].ActorID != AdminRole || r.Bypass[0].Mode != "pull_request" {
		t.Errorf("bypass %+v, want the admin role for pull requests only", r.Bypass)
	}
	if r.PullRequest.Approvals != 1 || r.PullRequest.LastPushApproval {
		t.Errorf("pull request rule %+v", r.PullRequest)
	}
}

// SPEC-gumbo-setup SCN-003.
// covers REQ-SET-009, REQ-SET-011
func TestSetupKeepsStricterRulesAndStopsWhenRefused(t *testing.T) {
	other := json.RawMessage(`{"type":"required_signatures"}`)
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}, checks: []string{"test"}, refuse: 2, nextID: 41,
		rulesets: []Ruleset{{ID: 41, Name: Name, Enforcement: "active", Include: []string{DefaultBranch},
			PullRequest: &PullRequest{Approvals: 2}, Other: []json.RawMessage{other}}}}

	out, code := run(t, f, true)
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	contains(t, out,
		"kept: ruleset gumbo already requires 2 approvals, more than the 1 Gumbo plans",
		"made: block deleting main",
		"refused: block force pushes to main: Validation Failed (HTTP 422)",
		"not made: require linear history on main")
	if strings.Contains(out, "require 1 approval") {
		t.Errorf("planned fewer approvals than the repository has:\n%s", out)
	}
	if f.saves != 2 {
		t.Errorf("%d saves, want 2: none after the refusal", f.saves)
	}
	r := f.gumbo(t)
	if r.PullRequest.Approvals != 2 {
		t.Errorf("approvals %d, want 2 kept", r.PullRequest.Approvals)
	}
	if !r.Deletion || r.NonFastForward || r.LinearHistory {
		t.Errorf("ruleset %+v: want only the first change made", r)
	}
	if len(r.Other) != 1 || !strings.Contains(string(r.Other[0]), "required_signatures") {
		t.Errorf("a rule Gumbo doesn't plan was lost: %s", r.Other)
	}

	// A stricter rule in another ruleset stays too, and is named.
	g := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}, checks: []string{"test"},
		rulesets: []Ruleset{{ID: 7, Name: "main rules", Enforcement: "active", Include: []string{"refs/heads/main"},
			PullRequest: &PullRequest{Approvals: 3}}}}
	out, _ = run(t, g, false)
	contains(t, out, "kept: ruleset main rules requires 3 approvals")
}

// SPEC-gumbo-setup SCN-004.
// covers REQ-SET-010, REQ-SET-012
func TestSetupWhatCantBeSetYet(t *testing.T) {
	private := &fakeForge{repo: Repo{Name: "example/secret", Private: true, DefaultBranch: "main"}, writers: []string{"ana"},
		settings: Settings{DeleteBranchOnMerge: true, AllowSquashMerge: true, WorkflowPermissions: "read",
			DependabotAlerts: true, SecurityUpdates: true}}
	for _, apply := range []bool{false, true} {
		out, code := run(t, private, apply)
		if code != 0 || private.saves != 0 {
			t.Fatalf("private repository: exit %d, %d saves\n%s", code, private.saves, out)
		}
		contains(t, out, "no ruleset planned", "branch rules need a paid plan or a public repository")
		if strings.Contains(out, "  - ") || strings.Contains(out, "made:") {
			t.Errorf("planned changes for a repository without rulesets:\n%s", out)
		}
	}

	noCI := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}}
	out, code := run(t, noCI, true)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	contains(t, out, "no GitHub Actions check run and no commit status reported on the head commit of any of the 30 most recently updated pull requests into main",
		"checks can be required once CI has run on a pull request")
	if strings.Contains(out, "status checks to pass") {
		t.Errorf("required a check when none reported:\n%s", out)
	}
	if r := noCI.gumbo(t); r.Checks != nil {
		t.Errorf("checks rule %+v, want none", r.Checks)
	}

	// Pull requests without checks, and a default branch whose commit has some, still require none:
	// only the 30 most recently updated pull requests count.
	var pulls []string
	for i := range 40 {
		pulls = append(pulls, fmt.Sprintf("pr-%d", i))
	}
	quiet := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"}, pulls: pulls,
		commits: map[string][]Reported{"main-head": actions("test"), "pr-35": actions("test")}}
	out, _ = run(t, quiet, false)
	contains(t, out, "checks can be required once CI has run on a pull request")
	if strings.Contains(out, "status checks to pass") {
		t.Errorf("required a check that reported on no recent pull request:\n%s", out)
	}
	if len(quiet.looked) != 30 {
		t.Errorf("looked at %d commits, want the 30 most recently updated pull requests' heads", len(quiet.looked))
	}
}

// SPEC-gumbo-setup SCN-005.
// covers REQ-SET-006
func TestSetupTakesChecksFromPullRequests(t *testing.T) {
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"},
		// The most recently updated pull request has no check yet; the next one reported test
		// (twice: a failed run and its rerun count alike) and build; an older one reported lint.
		pulls: []string{"pr-3", "pr-2", "pr-1"},
		commits: map[string][]Reported{
			"pr-2":      actions("test", "build", "test"),
			"pr-1":      actions("lint"),
			"main-head": actions("test", "build", "update-go_modules-graph"),
		}}
	out, code := run(t, f, false)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	contains(t, out, "  - require status checks to pass, with the branch up to date: build, test")
	if strings.Contains(out, "update-go_modules-graph") || strings.Contains(out, "lint") {
		t.Errorf("required a check that didn't report on the latest pull request with checks:\n%s", out)
	}
	if !slices.Equal(f.looked, []string{"pr-3", "pr-2"}) {
		t.Errorf("read checks on %v, want the pull requests' heads up to the first with checks", f.looked)
	}

	if _, code := run(t, f, true); code != 0 {
		t.Fatalf("apply exited %d", code)
	}
	r := f.gumbo(t)
	var got []string
	for _, c := range r.Checks.Contexts {
		got = append(got, c.Context)
	}
	if !r.Checks.Strict || !slices.Equal(got, []string{"build", "test"}) {
		t.Errorf("checks rule %+v, want build and test with the branch up to date", r.Checks)
	}

	out, _ = run(t, f, false)
	contains(t, out, "already in place")
	if strings.Contains(out, "require check") || strings.Contains(out, "status checks to pass") {
		t.Errorf("a second setup planned a change to the required checks:\n%s", out)
	}
}

// SPEC-gumbo-setup SCN-006.
// covers REQ-SET-006, REQ-SET-013
func TestSetupRequiresOnlyCIChecks(t *testing.T) {
	coderabbit := Reported{Name: "CodeRabbit", App: "coderabbitai"}
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"},
		// The latest pull request has only the review app's check; the one before has CI's too.
		pulls: []string{"pr-3", "pr-2", "pr-1"},
		commits: map[string][]Reported{
			"pr-3": {coderabbit},
			"pr-2": append(actions("test"), coderabbit, Reported{Name: "ci/circleci", Status: true},
				Reported{Name: "Sonar", App: "sonarcloud"}, coderabbit),
			"pr-1": {{Name: "Old", App: "olderapp"}},
		}}
	out, code := run(t, f, false)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	contains(t, out, "  - require status checks to pass, with the branch up to date: ci/circleci, test",
		"note: check CodeRabbit, from the coderabbitai app, is not required",
		"note: check Sonar, from the sonarcloud app, is not required",
		"a person can require it by hand")
	if strings.Count(out, "check CodeRabbit") != 1 {
		t.Errorf("CodeRabbit named other than once:\n%s", out)
	}
	if strings.Contains(out, "Old") {
		t.Errorf("named a check from a pull request setup didn't read:\n%s", out)
	}
	if !slices.Equal(f.looked, []string{"pr-3", "pr-2"}) {
		t.Errorf("read checks on %v, want the heads up to the first with CI's checks", f.looked)
	}

	if _, code := run(t, f, true); code != 0 {
		t.Fatalf("apply exited %d", code)
	}
	var got []string
	for _, c := range f.gumbo(t).Checks.Contexts {
		got = append(got, c.Context)
	}
	if !slices.Equal(got, []string{"ci/circleci", "test"}) {
		t.Errorf("required %v, want ci/circleci and test, not CodeRabbit", got)
	}
}

// Where no CI check reported on any recent pull request, other apps' checks on the latest one are
// still named, and none is required.
// covers REQ-SET-012, REQ-SET-013
func TestSetupNamesOtherAppsWithoutCI(t *testing.T) {
	f := &fakeForge{repo: publicRepo(), writers: []string{"ana", "ben"},
		pulls: []string{"pr-2", "pr-1"},
		commits: map[string][]Reported{
			"pr-2": {{Name: "CodeRabbit", App: "coderabbitai"}},
			"pr-1": {{Name: "Sonar", App: "sonarcloud"}},
		}}
	out, _ := run(t, f, false)
	contains(t, out, "checks can be required once CI has run on a pull request",
		"note: check CodeRabbit, from the coderabbitai app, is not required", "a person can require it by hand")
	if strings.Contains(out, "status checks to pass") || strings.Contains(out, "Sonar") {
		t.Errorf("required a check, or named one not on the latest pull request:\n%s", out)
	}
	if len(f.looked) != 2 {
		t.Errorf("looked at %v, want both pull requests' heads", f.looked)
	}
}

// The GitHub adapter reads each check run with its app, and each commit status.
// covers REQ-SET-006, REQ-SET-013
func TestDecodeReported(t *testing.T) {
	runs, err := decodeReported([]byte(`{"name":"test","app":"github-actions"}
{"name":"CodeRabbit","app":"coderabbitai"}
`), false)
	if err != nil {
		t.Fatal(err)
	}
	statuses, err := decodeReported([]byte(`{"name":"ci/circleci"}`), true)
	if err != nil {
		t.Fatal(err)
	}
	all := append(runs, statuses...)
	if len(all) != 3 || !all[0].CI() || all[1].CI() || all[1].App != "coderabbitai" || !all[2].CI() {
		t.Errorf("decoded %+v", all)
	}
	if _, err := decodeReported([]byte("not json"), false); err == nil {
		t.Error("decoded a check from text that isn't JSON")
	}
}

// The GitHub adapter keeps rules and parameters Gumbo doesn't plan when it rewrites a ruleset.
// covers REQ-SET-003, REQ-SET-008, REQ-SET-009
func TestRulesetJSONRoundTrip(t *testing.T) {
	in := `{"id":9,"name":"gumbo","target":"branch","enforcement":"active",
	  "bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"pull_request"}],
	  "conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},
	  "rules":[{"type":"deletion"},{"type":"non_fast_forward"},{"type":"required_signatures"},
	    {"type":"pull_request","parameters":{"required_approving_review_count":2,"dismiss_stale_reviews_on_push":true,
	      "require_code_owner_review":false,"require_last_push_approval":false,"required_review_thread_resolution":true,
	      "allowed_merge_methods":["squash"]}},
	    {"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":true,
	      "do_not_enforce_on_create":true,"required_status_checks":[{"context":"test","integration_id":15368}]}}]}`
	r, err := DecodeRuleset([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != 9 || !r.Deletion || !r.NonFastForward || r.LinearHistory || r.PullRequest.Approvals != 2 ||
		!r.Checks.Strict || r.Checks.Contexts[0].Context != "test" || len(r.Other) != 1 || *r.Bypass[0].ActorID != AdminRole {
		t.Fatalf("decoded %+v", r)
	}
	out, err := EncodeRuleset(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"target":"branch"`, `"allowed_merge_methods":["squash"]`, `"do_not_enforce_on_create":true`,
		`"integration_id":15368`, `{"type":"required_signatures"}`, `"required_approving_review_count":2`,
		`"bypass_mode":"pull_request"`, `"include":["~DEFAULT_BRANCH"]`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("encoded ruleset lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(string(out), `"id":`) {
		t.Errorf("encoded ruleset carries its id in the body:\n%s", out)
	}
	if !upgradeNotice("gh api repos/x: exit status 1: gh: Upgrade to GitHub Pro or make this repository public to enable this feature. (HTTP 403)") {
		t.Error("didn't recognise GitHub's upgrade notice")
	}
}
