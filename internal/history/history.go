// Package history turns a repository's dispatch pull requests into one Markdown page
// (SPEC-gumbo-history): every run and its outcome, with totals, from what the forge already
// shows the public. It reads pull request data only, never run records (REQ-HIS-010). With JSON
// set it prints the dispatch feed of the same pull requests instead (SPEC-gumbo-feed, REQ-FED-010).
package history

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Noladev/gumbo/internal/feed"
)

// BranchPrefix starts the head branch of every pull request a dispatch opens.
const BranchPrefix = "gumbo/"

// PR is a pull request as the forge lists it.
type PR struct {
	Number int
	URL    string
	Head   string // head branch name
	State  string // OPEN, MERGED or CLOSED
	Body   string
}

// Forge lists a repository's pull requests: GitHub through gh, or a fake in tests.
type Forge interface {
	// PullRequests returns every pull request in the repository, open, merged or closed.
	PullRequests(ctx context.Context, dir string) ([]PR, error)
}

// Config is one history run.
type Config struct {
	Repo  string // the repository's directory; the forge is asked about it
	Forge Forge
	Out   string // "" prints the page; otherwise the page goes to this file
	JSON  bool   // the dispatch feed in place of the page (REQ-FED-010)
	W     io.Writer
}

// Run writes the page to c.W, or to c.Out and prints only that path (REQ-HIS-009). With c.JSON
// it writes the dispatch feed of the same pull requests in place of the page (REQ-FED-010).
func Run(ctx context.Context, c Config) error {
	prs, err := c.Forge.PullRequests(ctx, c.Repo)
	if err != nil {
		return fmt.Errorf("history: listing pull requests: %w", err)
	}
	page := Page(prs)
	if c.JSON {
		var b bytes.Buffer
		if err := feed.Write(&b, Feed(prs)); err != nil {
			return err
		}
		page = b.String()
	}
	if c.Out == "" {
		_, err := io.WriteString(c.W, page)
		return err
	}
	if dir := filepath.Dir(c.Out); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(c.Out, []byte(page), 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintln(c.W, c.Out)
	return err
}

// Row is one pull request's line on the page.
type Row struct {
	Number   int
	URL      string
	Evidence bool // the description has a "# Dispatch" heading
	Spec     string
	Issue    int
	Attempts int
	Approved int
	FirstOK  bool // the first "## Attempt" heading ends in ": approved"
	CI       []string
	Outcome  string // merged, closed or open
}

var (
	dispatchHead = regexp.MustCompile(`(?m)^# Dispatch\b`)
	specLine     = regexp.MustCompile(`(?m)^- Spec:[ \t]*(.*?)[ \t]*$`)
	closesLine   = regexp.MustCompile(`(?m)^- Closes #(\d+)\b`)
	attemptHead  = regexp.MustCompile(`(?m)^## Attempt\b.*$`)
	ciHead       = regexp.MustCompile(`(?m)^## CI after push \d+:(.*)$`)
)

// Parse reads one pull request into its row (REQ-HIS-003 to REQ-HIS-007).
func Parse(p PR) Row {
	r := Row{Number: p.Number, URL: p.URL, Outcome: outcome(p.State)}
	body := strings.ReplaceAll(p.Body, "\r\n", "\n")
	if !dispatchHead.MatchString(body) {
		return r // no evidence: only the outcome is known (REQ-HIS-007)
	}
	r.Evidence = true
	if m := specLine.FindStringSubmatch(body); m != nil {
		r.Spec = strings.Trim(m[1], "`")
	}
	if m := closesLine.FindStringSubmatch(body); m != nil {
		r.Issue, _ = strconv.Atoi(m[1])
	}
	for i, h := range attemptHead.FindAllString(body, -1) {
		r.Attempts++
		ok := strings.HasSuffix(strings.TrimSpace(h), ": approved")
		if ok {
			r.Approved++
		}
		if i == 0 {
			r.FirstOK = ok
		}
	}
	for _, m := range ciHead.FindAllStringSubmatch(body, -1) {
		r.CI = append(r.CI, strings.TrimSpace(m[1]))
	}
	return r
}

// Feed is the dispatch feed of the dispatch pull requests among prs, built from them alone
// (REQ-FED-010): by pull request number, steps in the order of their evidence, no times.
func Feed(prs []PR) *feed.Feed {
	var pub []feed.PublicPR
	for _, p := range prs {
		if strings.HasPrefix(p.Head, BranchPrefix) {
			pub = append(pub, feed.PublicPR{Number: p.Number, URL: p.URL, Head: p.Head, Outcome: outcome(p.State), Body: p.Body})
		}
	}
	return feed.Public(pub)
}

func outcome(state string) string {
	switch strings.ToUpper(state) {
	case "MERGED":
		return "merged"
	case "CLOSED":
		return "closed"
	default:
		return "open"
	}
}

// Page renders the dispatch pull requests among prs, highest number first (REQ-HIS-001,
// REQ-HIS-002, REQ-HIS-008).
func Page(prs []PR) string {
	var rows []Row
	for _, p := range prs {
		if strings.HasPrefix(p.Head, BranchPrefix) {
			rows = append(rows, Parse(p))
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Number > rows[j].Number })
	merged, closed, first := 0, 0, 0
	for _, r := range rows {
		switch r.Outcome {
		case "merged":
			merged++
		case "closed":
			closed++
		}
		if r.FirstOK {
			first++
		}
	}
	var b strings.Builder
	b.WriteString("# Factory runs\n\n")
	b.WriteString("Every pull request a Gumbo dispatch opened in this repository, from the evidence in its\n")
	b.WriteString("description. Regenerate this page with `gumbo history`.\n\n")
	fmt.Fprintf(&b, "- Pull requests: %d\n- Merged: %d\n- Closed without merging: %d\n- Approved on their first attempt: %d\n\n",
		len(rows), merged, closed, first)
	b.WriteString("| Pull request | Spec | Issue | Attempts | CI pushes | Outcome |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n",
			r.prCell(), r.specCell(), r.issueCell(), r.attemptsCell(), r.ciCell(), r.Outcome)
	}
	return b.String()
}

func cell(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "|", `\|`))
	if s == "" {
		return "-"
	}
	return s
}

func (r Row) prCell() string {
	if r.URL == "" {
		return fmt.Sprintf("#%d", r.Number)
	}
	return fmt.Sprintf("[#%d](%s)", r.Number, r.URL)
}

func (r Row) specCell() string {
	if r.Spec == "" {
		return "-"
	}
	return "`" + cell(strings.ReplaceAll(r.Spec, "`", "")) + "`"
}

// issueCell links the issue when the pull request's address shows where issues live.
func (r Row) issueCell() string {
	if r.Issue == 0 {
		return "-"
	}
	if i := strings.LastIndex(r.URL, "/pull/"); i >= 0 {
		return fmt.Sprintf("[#%d](%s/issues/%d)", r.Issue, r.URL[:i], r.Issue)
	}
	return fmt.Sprintf("#%d", r.Issue)
}

func (r Row) attemptsCell() string {
	if !r.Evidence {
		return "no evidence"
	}
	return fmt.Sprintf("%d of %d", r.Approved, r.Attempts)
}

func (r Row) ciCell() string {
	return cell(strings.Join(r.CI, ", "))
}

// GitHub is the Forge for github.com, through the person's own gh login.
type GitHub struct{}

// PullRequests lists every pull request, in any state, with gh.
func (GitHub) PullRequests(ctx context.Context, dir string) ([]PR, error) {
	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--state", "all", "--limit", "100000",
		"--json", "number,url,headRefName,state,body")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var raw []struct {
		Number      int    `json:"number"`
		URL         string `json:"url"`
		HeadRefName string `json:"headRefName"`
		State       string `json:"state"`
		Body        string `json:"body"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("reading gh pr list: %w", err)
	}
	prs := make([]PR, 0, len(raw))
	for _, p := range raw {
		prs = append(prs, PR{Number: p.Number, URL: p.URL, Head: p.HeadRefName, State: p.State, Body: p.Body})
	}
	return prs, nil
}
