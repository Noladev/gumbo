package clean

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Noladev/gumbo/internal/history"
)

// GitHub is the Forge for github.com, through the person's own gh login.
type GitHub struct{}

// PullRequests lists every pull request, in any state.
func (GitHub) PullRequests(ctx context.Context, dir string) ([]history.PR, error) {
	return history.GitHub{}.PullRequests(ctx, dir)
}

// PushedBranches lists the repository's branches starting with gumbo/.
func (GitHub) PushedBranches(ctx context.Context, dir string) ([]string, error) {
	out, err := gh(ctx, dir, "api", "--paginate", "repos/{owner}/{repo}/git/matching-refs/heads/"+BranchPrefix, "--jq", ".[].ref")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, ref := range strings.Fields(out) {
		names = append(names, strings.TrimPrefix(ref, "refs/heads/"))
	}
	return names, nil
}

// DeleteBranch deletes one pushed gumbo/ branch.
func (GitHub) DeleteBranch(ctx context.Context, dir, name string) error {
	if !safeBranch.MatchString(name) {
		return fmt.Errorf("branch %q isn't one clean deletes", name)
	}
	_, err := gh(ctx, dir, "api", "-X", "DELETE", "repos/{owner}/{repo}/git/refs/heads/"+name)
	return err
}

func gh(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gh %s: %w: %s", strings.Join(args[:min(3, len(args))], " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}
