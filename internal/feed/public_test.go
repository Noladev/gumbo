package feed

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/dispatch"
)

// SPEC-gumbo-feed SCN-005. covers REQ-FED-010: a feed from pull requests alone passes the feed
// schema, lists them by number, gives each one's steps in the order of its evidence with no
// times, and names the run records and CI jobs its evidence lists.
func TestPublicFeed(t *testing.T) {
	repo := t.TempDir()
	fx := writeDispatch(t, repo, t0, false)
	body, err := os.ReadFile(filepath.Join(fx.dir, "evidence.md"))
	if err != nil {
		t.Fatal(err)
	}
	// The pull requests are all there is: no run folder to read from.
	if err := os.RemoveAll(filepath.Join(repo, ".gumbo")); err != nil {
		t.Fatal(err)
	}
	closedID := "0" + fx.id[1:]
	if closedID == fx.id {
		closedID = "1" + fx.id[1:]
	}
	closedBody := strings.Join([]string{
		"# Dispatch " + closedID + ": NOT READY",
		"",
		"- Spec: `specs/b.md`",
		"- Author: author; judge: judge",
		"",
		"## Attempt 1 (TASK-2): no verdict",
		"",
		"| Check | Exit | Seconds |",
		"|---|---|---|",
		"| `go vet ./...` | 1 | 0.5 |",
		"| `echo a \\| b` | 0 | 0.1 |",
		"",
		"Review by judge: **no verdict**",
		"- secret output",
		"",
		"Run records:`aaaaaaaaaaaaaaa1.json`, `aaaaaaaaaaaaaaa2.json`",
	}, "\r\n")
	prs := []PublicPR{
		{Number: 12, URL: "https://github.com/o/r/pull/12", Head: "gumbo/" + closedID, Outcome: "closed", Body: closedBody},
		{Number: 7, URL: prURL, Head: "gumbo/" + fx.id, Outcome: "merged", Body: string(body)},
		{Number: 9, URL: "https://github.com/o/r/pull/9", Head: "gumbo/abcdefghij", Outcome: "open", Body: "Replaced by hand."},
	}
	var out bytes.Buffer
	if err := Write(&out, Public(prs)); err != nil {
		t.Fatal(err)
	}
	f := checkFeed(t, out.Bytes())
	noLeaks(t, out.Bytes(), repo)
	if f.Source != SourcePullRequests || len(f.Dispatches) != 3 {
		t.Fatalf("feed: %+v", f)
	}
	merged, noEvidence, closed := f.Dispatches[0], f.Dispatches[1], f.Dispatches[2]
	if merged.ID != fx.id || noEvidence.ID != "abcdefghij" || closed.ID != closedID {
		t.Fatalf("dispatches out of pull request order: %s %s %s", merged.ID, noEvidence.ID, closed.ID)
	}
	for _, d := range f.Dispatches {
		for _, s := range d.Steps {
			if s.At != nil || s.Inferred {
				t.Fatalf("dispatch %s: a step has a time: %+v", d.ID, s)
			}
		}
	}

	// The merged pull request: its evidence lists the attempts, then the CI rounds.
	if merged.Spec != "specs/a.md" || merged.Outcome != "merged" || merged.Issue != 5 ||
		merged.PullRequest == nil || merged.PullRequest.Number != 7 || merged.PullRequest.URL != prURL {
		t.Fatalf("merged dispatch facts: %+v %+v", merged, merged.PullRequest)
	}
	var got []string
	for _, s := range merged.Steps {
		got = append(got, summarize(s))
	}
	want := []string{
		"author-started a1", "check-started a1 exit0", "judge-started a1", "verdict a1 veto",
		"author-started a2", "check-started a2 exit0", "judge-started a2", "verdict a2 approve",
		"author-started a3 ci1", "check-started a3 ci1 exit0", "judge-started a3 ci1", "verdict a3 ci1 approve",
		"ci-wait-started push1", "ci-wait-ended push1 build=fail lint=pass failed",
		"ci-wait-started push2", "ci-wait-ended push2 build=pass lint=pass passed",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("steps:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var actors []string
	for _, a := range merged.Actors {
		actors = append(actors, fmt.Sprintf("%s %s %s %s %s %d", a.ID, a.Kind, a.Role, a.Engine, a.Record+a.Name, a.Attempt))
	}
	want = nil
	for _, a := range fx.attempts {
		want = append(want, fmt.Sprintf("%s agent author author %s %d", a.Record.ID, a.Record.ID, a.N),
			fmt.Sprintf("%s agent judge judge %s %d", a.JudgeRec.ID, a.JudgeRec.ID, a.N))
	}
	want = append(want, "ci:build check   build 0", "ci:lint check   lint 0")
	if strings.Join(actors, "\n") != strings.Join(want, "\n") {
		t.Fatalf("actors:\n%s\nwant:\n%s", strings.Join(actors, "\n"), strings.Join(want, "\n"))
	}
	for _, s := range merged.Steps {
		var a *dispatch.Attempt
		if s.Attempt > 0 {
			a = fx.attempts[s.Attempt-1]
		}
		switch s.Kind {
		case dispatch.EventAuthor:
			if s.Actor != a.Record.ID {
				t.Errorf("author-started %d: actor %q", s.Attempt, s.Actor)
			}
		case dispatch.EventCheck:
			if s.Actor != a.Record.ID || s.Command != checkCmd || s.Check != 1 || *s.Seconds != 2.5 {
				t.Errorf("check step %d: %+v", s.Attempt, s)
			}
		case dispatch.EventJudge:
			if s.Actor != a.JudgeRec.ID {
				t.Errorf("judge-started %d: actor %q", s.Attempt, s.Actor)
			}
		case dispatch.EventVerdict:
			if s.Actor != a.JudgeRec.ID || strings.Join(s.Reasons, ",") != strings.Join(a.JudgeRec.Verdict.Reasons, ",") {
				t.Errorf("verdict %d: %+v", s.Attempt, s)
			}
		case dispatch.EventCIWaitEnd:
			for _, j := range s.Jobs {
				if j.Actor != CheckID(j.Name) {
					t.Errorf("CI job %s: actor %q", j.Name, j.Actor)
				}
			}
		}
	}

	// A description someone replaced: only the outcome is known.
	if noEvidence.Outcome != "open" || noEvidence.Spec != "" || len(noEvidence.Steps) != 0 || len(noEvidence.Actors) != 0 {
		t.Fatalf("dispatch without evidence: %+v", noEvidence)
	}

	// The closed pull request: two checks, and a judge that gave no verdict.
	got = nil
	for _, s := range closed.Steps {
		got = append(got, summarize(s)+" "+s.Task+" "+s.Command+" "+s.Actor)
	}
	want = []string{
		"author-started a1 TASK-2  aaaaaaaaaaaaaaa1",
		"check-started a1 exit1 TASK-2 go vet ./... aaaaaaaaaaaaaaa1",
		"check-started a1 exit0 TASK-2 echo a | b aaaaaaaaaaaaaaa1",
		"judge-started a1 TASK-2  aaaaaaaaaaaaaaa2",
		"verdict a1 none TASK-2  aaaaaaaaaaaaaaa2",
	}
	if closed.Outcome != "closed" || closed.Spec != "specs/b.md" || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("closed dispatch %s %s, steps:\n%s\nwant:\n%s", closed.Outcome, closed.Spec, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// covers REQ-FED-010: no pull requests make a feed with no dispatches, not null.
func TestPublicFeedEmpty(t *testing.T) {
	var out bytes.Buffer
	if err := Write(&out, Public(nil)); err != nil {
		t.Fatal(err)
	}
	if f := checkFeed(t, out.Bytes()); f.Dispatches == nil || len(f.Dispatches) != 0 {
		t.Fatalf("feed: %s", out.String())
	}
}
