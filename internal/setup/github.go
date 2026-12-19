package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
)

// GitHub is the Forge for github.com, through the person's own gh login.
type GitHub struct{}

func gh(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(string(out))
		}
		return out, fmt.Errorf("gh %s: %w: %s", strings.Join(args[:min(2, len(args))], " "), err, msg)
	}
	return out, nil
}

func (GitHub) Repo(ctx context.Context, dir string) (Repo, error) {
	out, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}")
	if err != nil {
		return Repo{}, err
	}
	var raw struct {
		FullName      string `json:"full_name"`
		Private       bool   `json:"private"`
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return Repo{}, err
	}
	r := Repo{Name: raw.FullName, Private: raw.Private, DefaultBranch: raw.DefaultBranch, RulesetsOffered: true}
	if r.Private {
		// A private repository on a free plan answers the rulesets endpoint with an upgrade notice.
		if _, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/rulesets"); err != nil {
			if !upgradeNotice(err.Error()) {
				return Repo{}, err
			}
			r.RulesetsOffered = false
		}
	}
	return r, nil
}

func upgradeNotice(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "upgrade to github pro") || strings.Contains(m, "make this repository public")
}

func (GitHub) Writers(ctx context.Context, dir string) ([]string, error) {
	out, err := gh(ctx, dir, nil, "api", "--paginate", "repos/{owner}/{repo}/collaborators?permission=push&per_page=100", "--jq", ".[].login")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func (GitHub) PullRequests(ctx context.Context, dir, base string, limit int) ([]string, error) {
	q := url.Values{}
	q.Set("base", base)
	q.Set("state", "all")
	q.Set("sort", "updated")
	q.Set("direction", "desc")
	q.Set("per_page", strconv.Itoa(limit))
	out, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/pulls?"+q.Encode(), "--jq", ".[].head.sha")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func (GitHub) CommitChecks(ctx context.Context, dir, sha string) ([]Reported, error) {
	runs, err := gh(ctx, dir, nil, "api", "--paginate", "repos/{owner}/{repo}/commits/"+url.PathEscape(sha)+"/check-runs?per_page=100",
		"--jq", ".check_runs[] | {name: .name, app: (.app.slug // \"\")}")
	if err != nil {
		return nil, err
	}
	statuses, err := gh(ctx, dir, nil, "api", "--paginate", "repos/{owner}/{repo}/commits/"+url.PathEscape(sha)+"/statuses?per_page=100",
		"--jq", ".[] | {name: .context}")
	if err != nil {
		return nil, err
	}
	reported, err := decodeReported(runs, false)
	if err != nil {
		return nil, fmt.Errorf("check runs on %s: %w", sha, err)
	}
	more, err := decodeReported(statuses, true)
	if err != nil {
		return nil, fmt.Errorf("commit statuses on %s: %w", sha, err)
	}
	return append(reported, more...), nil
}

// decodeReported reads a stream of {"name", "app"} objects, one per check.
func decodeReported(data []byte, status bool) ([]Reported, error) {
	var out []Reported
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var r struct {
			Name string `json:"name"`
			App  string `json:"app"`
		}
		if err := dec.Decode(&r); err != nil {
			return nil, err
		}
		out = append(out, Reported{Name: r.Name, App: r.App, Status: status})
	}
	return out, nil
}

func (GitHub) Rulesets(ctx context.Context, dir string) ([]Ruleset, error) {
	out, err := gh(ctx, dir, nil, "api", "--paginate", "repos/{owner}/{repo}/rulesets?includes_parents=false&per_page=100", "--jq", `.[] | select(.target == "branch") | .id`)
	if err != nil {
		return nil, err
	}
	var sets []Ruleset
	for _, id := range strings.Fields(string(out)) {
		if _, err := strconv.Atoi(id); err != nil {
			return nil, fmt.Errorf("ruleset id %q isn't a number", id)
		}
		body, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/rulesets/"+id)
		if err != nil {
			return nil, err
		}
		r, err := DecodeRuleset(body)
		if err != nil {
			return nil, fmt.Errorf("ruleset %s: %w", id, err)
		}
		sets = append(sets, r)
	}
	return sets, nil
}

func (GitHub) SaveRuleset(ctx context.Context, dir string, r Ruleset) (int, error) {
	body, err := EncodeRuleset(r)
	if err != nil {
		return 0, err
	}
	args := []string{"api", "-X", "POST", "repos/{owner}/{repo}/rulesets", "--input", "-"}
	if r.ID != 0 {
		args = []string{"api", "-X", "PUT", "repos/{owner}/{repo}/rulesets/" + strconv.Itoa(r.ID), "--input", "-"}
	}
	out, err := gh(ctx, dir, body, args...)
	if err != nil {
		return 0, err
	}
	var saved struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(out, &saved); err != nil || saved.ID == 0 {
		return 0, fmt.Errorf("the forge didn't answer with the ruleset's id")
	}
	return saved.ID, nil
}

// notFound reports whether gh failed because the forge answered 404, which some settings
// endpoints use to say a feature is off.
func notFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "HTTP 404")
}

func (GitHub) Settings(ctx context.Context, dir string) (Settings, error) {
	out, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}")
	if err != nil {
		return Settings{}, err
	}
	type status struct {
		Status string `json:"status"`
	}
	var repo struct {
		DeleteBranchOnMerge bool `json:"delete_branch_on_merge"`
		AllowMergeCommit    bool `json:"allow_merge_commit"`
		AllowSquashMerge    bool `json:"allow_squash_merge"`
		AllowRebaseMerge    bool `json:"allow_rebase_merge"`
		Security            struct {
			SecretScanning status `json:"secret_scanning"`
			PushProtection status `json:"secret_scanning_push_protection"`
		} `json:"security_and_analysis"`
	}
	if err := json.Unmarshal(out, &repo); err != nil {
		return Settings{}, err
	}
	s := Settings{
		DeleteBranchOnMerge: repo.DeleteBranchOnMerge,
		AllowMergeCommit:    repo.AllowMergeCommit,
		AllowSquashMerge:    repo.AllowSquashMerge,
		AllowRebaseMerge:    repo.AllowRebaseMerge,
		SecretScanning:      repo.Security.SecretScanning.Status == "enabled",
		PushProtection:      repo.Security.PushProtection.Status == "enabled",
	}
	wf, err := workflowPermissions(ctx, dir)
	if err != nil {
		return Settings{}, err
	}
	s.WorkflowPermissions = wf.Default
	s.WorkflowsApprovePRs = wf.CanApprove

	// Dependabot alerts answer 204 when on and 404 when off.
	if _, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/vulnerability-alerts"); err == nil {
		s.DependabotAlerts = true
	} else if !notFound(err) {
		return Settings{}, err
	}
	var enabled struct {
		Enabled bool `json:"enabled"`
	}
	if out, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/automated-security-fixes"); err == nil {
		if err := json.Unmarshal(out, &enabled); err != nil {
			return Settings{}, err
		}
		s.SecurityUpdates = enabled.Enabled
	} else if !notFound(err) {
		return Settings{}, err
	}
	enabled.Enabled = false
	if out, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/private-vulnerability-reporting"); err == nil {
		if err := json.Unmarshal(out, &enabled); err != nil {
			return Settings{}, err
		}
		s.PrivateReporting = enabled.Enabled
	} else if !notFound(err) {
		return Settings{}, err
	}
	return s, nil
}

type ghWorkflowPermissions struct {
	Default    string `json:"default_workflow_permissions"`
	CanApprove bool   `json:"can_approve_pull_request_reviews"`
}

func workflowPermissions(ctx context.Context, dir string) (ghWorkflowPermissions, error) {
	var wf ghWorkflowPermissions
	out, err := gh(ctx, dir, nil, "api", "repos/{owner}/{repo}/actions/permissions/workflow")
	if err != nil {
		return wf, err
	}
	err = json.Unmarshal(out, &wf)
	return wf, err
}

func (GitHub) ChangeSetting(ctx context.Context, dir string, k Setting) error {
	patch := func(body string) error {
		_, err := gh(ctx, dir, []byte(body), "api", "-X", "PATCH", "repos/{owner}/{repo}", "--input", "-")
		return err
	}
	put := func(path string) error {
		_, err := gh(ctx, dir, nil, "api", "-X", "PUT", "repos/{owner}/{repo}/"+path)
		return err
	}
	// The workflow endpoint takes both values; the one not being changed is sent as it is.
	workflow := func(change func(*ghWorkflowPermissions)) error {
		wf, err := workflowPermissions(ctx, dir)
		if err != nil {
			return err
		}
		change(&wf)
		body, err := json.Marshal(wf)
		if err != nil {
			return err
		}
		_, err = gh(ctx, dir, body, "api", "-X", "PUT", "repos/{owner}/{repo}/actions/permissions/workflow", "--input", "-")
		return err
	}
	switch k {
	case DeleteMergedBranches:
		return patch(`{"delete_branch_on_merge":true}`)
	case MergeCommitsOff:
		return patch(`{"allow_merge_commit":false}`)
	case ReadOnlyWorkflowTokens:
		return workflow(func(wf *ghWorkflowPermissions) { wf.Default = "read" })
	case WorkflowsCantApprove:
		return workflow(func(wf *ghWorkflowPermissions) { wf.CanApprove = false })
	case DependabotAlertsOn:
		return put("vulnerability-alerts")
	case SecurityUpdatesOn:
		return put("automated-security-fixes")
	case SecretScanningOn:
		return patch(`{"security_and_analysis":{"secret_scanning":{"status":"enabled"}}}`)
	case PushProtectionOn:
		return patch(`{"security_and_analysis":{"secret_scanning_push_protection":{"status":"enabled"}}}`)
	case PrivateReportingOn:
		return put("private-vulnerability-reporting")
	}
	return fmt.Errorf("unknown setting %q", k)
}

type ghRule struct {
	Type       string                     `json:"type"`
	Parameters map[string]json.RawMessage `json:"parameters,omitempty"`
}

type ghRuleset struct {
	ID           int      `json:"id,omitempty"`
	Name         string   `json:"name"`
	Target       string   `json:"target"`
	Enforcement  string   `json:"enforcement"`
	BypassActors []Bypass `json:"bypass_actors"`
	Conditions   struct {
		RefName struct {
			Include []string `json:"include"`
			Exclude []string `json:"exclude"`
		} `json:"ref_name"`
	} `json:"conditions"`
	Rules []json.RawMessage `json:"rules"`
}

// DecodeRuleset reads a ruleset as GitHub's API returns it.
func DecodeRuleset(data []byte) (Ruleset, error) {
	var g ghRuleset
	if err := json.Unmarshal(data, &g); err != nil {
		return Ruleset{}, err
	}
	r := Ruleset{ID: g.ID, Name: g.Name, Enforcement: g.Enforcement, Bypass: g.BypassActors,
		Include: g.Conditions.RefName.Include, Exclude: g.Conditions.RefName.Exclude}
	for _, raw := range g.Rules {
		var rule ghRule
		if err := json.Unmarshal(raw, &rule); err != nil {
			return Ruleset{}, err
		}
		p := rule.Parameters
		var err error
		switch rule.Type {
		case "deletion":
			r.Deletion = true
		case "non_fast_forward":
			r.NonFastForward = true
		case "required_linear_history":
			r.LinearHistory = true
		case "pull_request":
			pr := &PullRequest{Extra: map[string]json.RawMessage{}}
			err = errors.Join(
				take(p, "required_approving_review_count", &pr.Approvals),
				take(p, "dismiss_stale_reviews_on_push", &pr.DismissStale),
				take(p, "require_last_push_approval", &pr.LastPushApproval),
				take(p, "required_review_thread_resolution", &pr.ThreadResolution),
				take(p, "require_code_owner_review", &pr.CodeOwnerReview))
			for k, v := range p {
				pr.Extra[k] = v
			}
			r.PullRequest = pr
		case "required_status_checks":
			c := &Checks{Extra: map[string]json.RawMessage{}}
			err = errors.Join(
				take(p, "strict_required_status_checks_policy", &c.Strict),
				take(p, "required_status_checks", &c.Contexts))
			for k, v := range p {
				c.Extra[k] = v
			}
			r.Checks = c
		default:
			r.Other = append(r.Other, raw)
		}
		if err != nil {
			return Ruleset{}, fmt.Errorf("rule %s: %w", rule.Type, err)
		}
	}
	return r, nil
}

// take moves one parameter out of p into v.
func take(p map[string]json.RawMessage, key string, v any) error {
	raw, ok := p[key]
	if !ok {
		return nil
	}
	delete(p, key)
	return json.Unmarshal(raw, v)
}

// EncodeRuleset writes a ruleset as GitHub's API takes it, keeping rules and parameters Gumbo
// doesn't plan.
func EncodeRuleset(r Ruleset) ([]byte, error) {
	g := ghRuleset{Name: r.Name, Target: "branch", Enforcement: r.Enforcement, BypassActors: r.Bypass}
	if g.BypassActors == nil {
		g.BypassActors = []Bypass{}
	}
	g.Conditions.RefName.Include = nonNil(r.Include)
	g.Conditions.RefName.Exclude = nonNil(r.Exclude)
	g.Rules = []json.RawMessage{}
	rule := func(typ string, params map[string]any) error {
		out := ghRule{Type: typ}
		if params != nil {
			out.Parameters = map[string]json.RawMessage{}
			for k, v := range params {
				b, err := json.Marshal(v)
				if err != nil {
					return err
				}
				out.Parameters[k] = b
			}
		}
		b, err := json.Marshal(out)
		g.Rules = append(g.Rules, b)
		return err
	}
	var errs []error
	if r.Deletion {
		errs = append(errs, rule("deletion", nil))
	}
	if r.NonFastForward {
		errs = append(errs, rule("non_fast_forward", nil))
	}
	if r.LinearHistory {
		errs = append(errs, rule("required_linear_history", nil))
	}
	if pr := r.PullRequest; pr != nil {
		params := map[string]any{}
		for k, v := range pr.Extra {
			params[k] = v
		}
		params["required_approving_review_count"] = pr.Approvals
		params["dismiss_stale_reviews_on_push"] = pr.DismissStale
		params["require_last_push_approval"] = pr.LastPushApproval
		params["required_review_thread_resolution"] = pr.ThreadResolution
		params["require_code_owner_review"] = pr.CodeOwnerReview
		errs = append(errs, rule("pull_request", params))
	}
	if c := r.Checks; c != nil {
		params := map[string]any{}
		for k, v := range c.Extra {
			params[k] = v
		}
		params["strict_required_status_checks_policy"] = c.Strict
		params["required_status_checks"] = nonNil(c.Contexts)
		errs = append(errs, rule("required_status_checks", params))
	}
	g.Rules = append(g.Rules, r.Other...)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return json.Marshal(g)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
