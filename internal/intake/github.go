package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// GitHub is the Tracker for github.com, through the person's own gh login.
type GitHub struct{}

func gh(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("gh %s: %w: %s", strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Labels and account names go into gh's --jq and URL paths, so they must be plain.
var plain = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:/-]*$`)

func (GitHub) DefaultBranch(ctx context.Context, dir string) (string, error) {
	out, err := gh(ctx, dir, "repo", "view", "--json", "defaultBranchRef", "--jq", ".defaultBranchRef.name")
	return strings.TrimSpace(string(out)), err
}

func (GitHub) Open(ctx context.Context, dir, label string) ([]Issue, error) {
	out, err := gh(ctx, dir, "issue", "list", "--state", "open", "--label", label, "--limit", "200",
		"--json", "number,title,body,labels,createdAt")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"createdAt"`
		Labels    []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	var issues []Issue
	for _, r := range raw {
		is := Issue{Number: r.Number, Title: r.Title, Body: r.Body, CreatedAt: r.CreatedAt}
		for _, l := range r.Labels {
			is.Labels = append(is.Labels, l.Name)
		}
		issues = append(issues, is)
	}
	return issues, nil
}

func (GitHub) Approver(ctx context.Context, dir string, issue int, label string) (string, error) {
	if !plain.MatchString(label) || strings.Contains(label, `"`) {
		return "", fmt.Errorf("label %q has characters intake won't pass to gh", label)
	}
	out, err := gh(ctx, dir, "api", "--paginate", "repos/{owner}/{repo}/issues/"+strconv.Itoa(issue)+"/events",
		"--jq", `.[] | select(.event == "labeled" and .label.name == "`+label+`") | .actor.login`)
	if err != nil {
		return "", err
	}
	lines := strings.Fields(string(out))
	if len(lines) == 0 {
		return "", nil
	}
	return lines[len(lines)-1], nil // the last time the label was added
}

func (GitHub) Permission(ctx context.Context, dir, user string) (string, error) {
	if !plain.MatchString(user) || strings.ContainsAny(user, " /") {
		return "", fmt.Errorf("account name %q has characters intake won't pass to gh", user)
	}
	out, err := gh(ctx, dir, "api", "repos/{owner}/{repo}/collaborators/"+user+"/permission", "--jq", ".permission")
	return strings.TrimSpace(string(out)), err
}

func (GitHub) Labels(ctx context.Context, dir string) ([]string, error) {
	out, err := gh(ctx, dir, "label", "list", "--limit", "500", "--json", "name", "--jq", ".[].name")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n"), nil
}

func (GitHub) CreateLabel(ctx context.Context, dir, name, color, description string) error {
	_, err := gh(ctx, dir, "label", "create", name, "--color", color, "--description", description)
	if err != nil && strings.Contains(err.Error(), "already exists") {
		return nil
	}
	return err
}

func (GitHub) AddLabel(ctx context.Context, dir string, issue int, label string) error {
	_, err := gh(ctx, dir, "issue", "edit", strconv.Itoa(issue), "--add-label", label)
	return err
}

func (GitHub) RemoveLabel(ctx context.Context, dir string, issue int, label string) error {
	_, err := gh(ctx, dir, "issue", "edit", strconv.Itoa(issue), "--remove-label", label)
	return err
}

func (GitHub) Comment(ctx context.Context, dir string, issue int, body string) error {
	_, err := gh(ctx, dir, "issue", "comment", strconv.Itoa(issue), "--body", body)
	return err
}
