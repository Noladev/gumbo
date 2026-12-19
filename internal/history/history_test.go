package history

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeForge lists pull requests from memory and counts how often it was asked.
type fakeForge struct {
	prs   []PR
	calls int
}

func (f *fakeForge) PullRequests(context.Context, string) ([]PR, error) {
	f.calls++
	return f.prs, nil
}

const url = "https://github.com/example/factory/pull/"

func evidence(spec string, issue string, sections ...string) string {
	b := "# Dispatch 0abc: READY, pull request ready for review\r\n\r\n- Spec: `" + spec + "`\r\n- Base: `abc`\r\n- Branch: `gumbo/0abc`\r\n"
	if issue != "" {
		b += "- Closes #" + issue + "\r\n"
	}
	for _, s := range sections {
		b += "\r\n" + s + "\r\n\r\nReview by antigravity: **approve**\r\n"
	}
	return b
}

func threeRuns() *fakeForge {
	return &fakeForge{prs: []PR{
		{Number: 3, URL: url + "3", Head: "gumbo/merged", State: "MERGED",
			Body: evidence("specs/a.md", "11", "## Attempt 1: approved", "## CI after push 1: passed")},
		{Number: 9, URL: url + "9", Head: "gumbo/open", State: "OPEN",
			Body: evidence("specs/c.md", "", "## Attempt 1 (TASK-1): approved")},
		{Number: 7, URL: url + "7", Head: "feature/by-hand", State: "MERGED",
			Body: evidence("specs/x.md", "12", "## Attempt 1: approved")},
		{Number: 5, URL: url + "5", Head: "gumbo/closed", State: "CLOSED",
			Body: evidence("specs/b.md", "13", "## Attempt 1: approved", "## Attempt 2 (CI round 1): vetoed",
				"## CI after push 1: failed", "## CI after push 2: timed out")},
	}}
}

// SPEC-gumbo-history SCN-001.
// covers REQ-HIS-001, REQ-HIS-002, REQ-HIS-003, REQ-HIS-004, REQ-HIS-005, REQ-HIS-006, REQ-HIS-008, REQ-HIS-010
func TestHistoryPageFromThreeRuns(t *testing.T) {
	dir := t.TempDir()
	// A run record the page must not use (REQ-HIS-010).
	runs := filepath.Join(dir, ".gumbo", "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "r1.json"), []byte(`{"id":"r1","usage":{"input_tokens":424242}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := threeRuns()
	var out bytes.Buffer
	if err := Run(context.Background(), Config{Repo: dir, Forge: f, W: &out}); err != nil {
		t.Fatal(err)
	}
	page := out.String()
	if f.calls != 1 {
		t.Fatalf("forge asked %d times", f.calls)
	}
	for _, want := range []string{
		"| Pull request | Spec | Issue | Attempts | CI pushes | Outcome |\n",
		"- Pull requests: 3\n", "- Merged: 1\n", "- Closed without merging: 1\n", "- Approved on their first attempt: 3\n",
		"| [#9](" + url + "9) | `specs/c.md` | - | 1 of 1 | - | open |\n",
		"| [#5](" + url + "5) | `specs/b.md` | [#13](https://github.com/example/factory/issues/13) | 1 of 2 | failed, timed out | closed |\n",
		"| [#3](" + url + "3) | `specs/a.md` | [#11](https://github.com/example/factory/issues/11) | 1 of 1 | passed | merged |\n",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "#7") || strings.Contains(page, "specs/x.md") {
		t.Fatalf("page lists a pull request from another branch:\n%s", page)
	}
	if strings.Contains(page, "424242") || strings.Contains(page, "token") {
		t.Fatalf("page carries run record data:\n%s", page)
	}
	// Highest number first, totals above the table.
	i9, i5, i3 := strings.Index(page, "[#9]"), strings.Index(page, "[#5]"), strings.Index(page, "[#3]")
	if !(i9 < i5 && i5 < i3) || strings.Index(page, "- Pull requests:") > strings.Index(page, "| Pull request |") {
		t.Fatalf("rows or totals out of order:\n%s", page)
	}
}

// SPEC-gumbo-history SCN-002. covers REQ-HIS-007
func TestHistoryDescriptionWithoutEvidence(t *testing.T) {
	f := &fakeForge{prs: []PR{{Number: 4, URL: url + "4", Head: "gumbo/edited", State: "CLOSED",
		Body: "Replaced by hand.\n\n- Spec: `specs/a.md`\n- Closes #2\n## Attempt 1: approved\n## CI after push 1: passed\n"}}}
	var out bytes.Buffer
	if err := Run(context.Background(), Config{Repo: t.TempDir(), Forge: f, W: &out}); err != nil {
		t.Fatal(err)
	}
	want := "| [#4](" + url + "4) | - | - | no evidence | - | closed |\n"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("page lacks %q:\n%s", want, out.String())
	}
	if !strings.Contains(out.String(), "- Approved on their first attempt: 0\n") {
		t.Fatalf("a row without evidence counted as approved:\n%s", out.String())
	}
}

// SPEC-gumbo-history SCN-003. covers REQ-HIS-009
func TestHistoryWritesThePage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "docs", "RUNS.md")
	var out bytes.Buffer
	if err := Run(context.Background(), Config{Repo: dir, Forge: threeRuns(), Out: path, W: &out}); err != nil {
		t.Fatal(err)
	}
	if out.String() != path+"\n" {
		t.Fatalf("printed %q, want only the path", out.String())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != Page(threeRuns().prs) {
		t.Fatalf("file isn't the page:\n%s", b)
	}
}

// covers REQ-HIS-002
func TestHistoryEmptyRepository(t *testing.T) {
	page := Page(nil)
	if !strings.Contains(page, "- Pull requests: 0\n") || !strings.HasSuffix(page, "|---|---|---|---|---|---|\n") {
		t.Fatalf("empty page:\n%s", page)
	}
}

// SPEC-gumbo-feed SCN-005. covers REQ-FED-010: --json prints the feed of the dispatch pull
// requests, from the forge alone, in place of the page, with no times.
func TestHistoryJSONFeed(t *testing.T) {
	dir := t.TempDir()
	runs := filepath.Join(dir, ".gumbo", "runs", "0abcdefghi")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	// A run record the feed must not use.
	if err := os.WriteFile(filepath.Join(runs, "r1.json"), []byte(`{"id":"r1","usage":{"input_tokens":424242}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	body := func(id string) string {
		return strings.ReplaceAll(evidence("specs/a.md", "11", "## Attempt 1: approved", "## CI after push 1: passed"),
			"# Dispatch 0abc:", "# Dispatch "+id+":") + "\r\n| CI check | Result |\r\n|---|---|\r\n| build | pass |\r\n"
	}
	f := &fakeForge{prs: []PR{
		{Number: 5, URL: url + "5", Head: "gumbo/0closed00", State: "CLOSED", Body: body("0closed00")},
		{Number: 3, URL: url + "3", Head: "gumbo/0merged00", State: "MERGED", Body: body("0merged00")},
		{Number: 7, URL: url + "7", Head: "feature/by-hand", State: "MERGED", Body: body("0byhand00")},
	}}
	var out bytes.Buffer
	if err := Run(context.Background(), Config{Repo: dir, Forge: f, JSON: true, W: &out}); err != nil {
		t.Fatal(err)
	}
	if f.calls != 1 {
		t.Fatalf("forge asked %d times", f.calls)
	}
	text := out.String()
	if strings.Contains(text, "# Factory runs") || strings.Contains(text, "424242") || strings.Contains(text, `"at"`) {
		t.Fatalf("not the feed alone:\n%s", text)
	}
	var got struct {
		Schema     string `json:"schema"`
		Source     string `json:"source"`
		Dispatches []struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
			Steps   []struct {
				Kind string `json:"kind"`
			} `json:"steps"`
		} `json:"dispatches"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	var b strings.Builder
	for _, d := range got.Dispatches {
		b.WriteString(d.ID + " " + d.Outcome + ":")
		for _, s := range d.Steps {
			b.WriteString(" " + s.Kind)
		}
		b.WriteString("\n")
	}
	want := "0merged00 merged: author-started judge-started verdict ci-wait-started ci-wait-ended\n" +
		"0closed00 closed: author-started judge-started verdict ci-wait-started ci-wait-ended\n"
	if got.Schema != "gumbo.dispatch-feed/v0" || got.Source != "pull-requests" || b.String() != want {
		t.Fatalf("feed %s %s:\n%s\nwant:\n%s", got.Schema, got.Source, b.String(), want)
	}

	// --out writes the feed in place of the page.
	path := filepath.Join(dir, "docs", "feed.json")
	out.Reset()
	if err := Run(context.Background(), Config{Repo: dir, Forge: f, JSON: true, Out: path, W: &out}); err != nil {
		t.Fatal(err)
	}
	if written, err := os.ReadFile(path); err != nil || !json.Valid(written) || out.String() != path+"\n" {
		t.Fatalf("wrote %q (err %v), printed %q", written, err, out.String())
	}
}
