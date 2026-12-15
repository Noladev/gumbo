package feed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/dispatch"
	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/lagniappe"
	"github.com/Noladev/gumbo/internal/record"
)

// validator checks a value against the parts of JSON Schema the published schemas use: $ref to
// $defs, type, const, enum, required, properties, additionalProperties, items, pattern,
// minLength, minimum and date-time.
type validator struct{ root map[string]any }

func feedSchema(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "schemas", "dispatch-feed.v0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("the feed schema isn't JSON: %v", err)
	}
	return s
}

func (v validator) conform(s map[string]any, x any, at string) error {
	if ref, ok := s["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/$defs/")
		def, ok := v.root["$defs"].(map[string]any)[name].(map[string]any)
		if !ok {
			return fmt.Errorf("%s: no definition %s", at, ref)
		}
		s = def
	}
	if c, ok := s["const"]; ok && fmt.Sprint(c) != fmt.Sprint(x) {
		return fmt.Errorf("%s: %v isn't %v", at, x, c)
	}
	if e, ok := s["enum"].([]any); ok {
		found := false
		for _, y := range e {
			found = found || y == x
		}
		if !found {
			return fmt.Errorf("%s: %v isn't one of %v", at, x, e)
		}
	}
	switch s["type"] {
	case "object":
		m, ok := x.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: not an object", at)
		}
		required, _ := s["required"].([]any)
		for _, r := range required {
			if _, ok := m[r.(string)]; !ok {
				return fmt.Errorf("%s: no %s", at, r)
			}
		}
		props, _ := s["properties"].(map[string]any)
		for k, y := range m {
			p, ok := props[k]
			if !ok {
				if s["additionalProperties"] == false {
					return fmt.Errorf("%s: %s isn't allowed", at, k)
				}
				continue
			}
			if err := v.conform(p.(map[string]any), y, at+"."+k); err != nil {
				return err
			}
		}
	case "array":
		a, ok := x.([]any)
		if !ok {
			return fmt.Errorf("%s: not an array", at)
		}
		for i, y := range a {
			if err := v.conform(s["items"].(map[string]any), y, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case "string":
		str, ok := x.(string)
		if !ok {
			return fmt.Errorf("%s: not a string", at)
		}
		if p, ok := s["pattern"].(string); ok && !regexp.MustCompile(p).MatchString(str) {
			return fmt.Errorf("%s: %q doesn't match %s", at, str, p)
		}
		if n, ok := s["minLength"].(float64); ok && float64(len(str)) < n {
			return fmt.Errorf("%s: too short", at)
		}
		if s["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
				return fmt.Errorf("%s: %v", at, err)
			}
		}
	case "integer", "number":
		n, ok := x.(float64)
		if !ok || (s["type"] == "integer" && n != float64(int64(n))) {
			return fmt.Errorf("%s: not an %s", at, s["type"])
		}
		if m, ok := s["minimum"].(float64); ok && n < m {
			return fmt.Errorf("%s: below %v", at, m)
		}
	case "boolean":
		if _, ok := x.(bool); !ok {
			return fmt.Errorf("%s: not a boolean", at)
		}
	}
	return nil
}

// checkFeed checks a printed feed against the published schema and returns it decoded.
func checkFeed(t *testing.T, out []byte) *Feed {
	t.Helper()
	s := feedSchema(t)
	var x any
	if err := json.Unmarshal(out, &x); err != nil {
		t.Fatalf("the feed isn't JSON: %v\n%s", err, out)
	}
	if err := (validator{s}).conform(s, x, "feed"); err != nil {
		t.Fatalf("the feed fails the feed schema: %v\n%s", err, out)
	}
	var f Feed
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		t.Fatal(err)
	}
	return &f
}

func printFeed(t *testing.T, runs string) []byte {
	t.Helper()
	f, err := Local(runs)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := Write(&b, f); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// eng is an engine with only a name: the evidence needs the author's and judge's IDs.
type eng string

func (e eng) ID() string { return string(e) }

func (e eng) Describe(context.Context) engine.Info { return engine.Info{} }

func (e eng) Run(context.Context, engine.Request) (*engine.Result, error) { return nil, nil }

func (e eng) Budget(context.Context) ([]engine.Window, error) { return nil, nil }

const (
	checkCmd = "go test ./..."
	prURL    = "https://github.com/o/r/pull/7"
)

var t0 = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

// fixture is a dispatch written into a run folder as gumbo dispatch writes it.
type fixture struct {
	id       string
	dir      string
	attempts []*dispatch.Attempt
}

// writeDispatch writes a dispatch that was vetoed once, then approved, then failed CI once and
// passed: its run records, its evidence.md and, with events, its events.jsonl.
func writeDispatch(t *testing.T, repo string, start time.Time, events bool) fixture {
	t.Helper()
	id := lagniappe.NewID(start)
	runDir := filepath.Join(repo, ".gumbo", "runs", id)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("ab", 32)
	pct := 42.0
	at := func(min int) time.Time { return start.Add(time.Duration(min) * time.Minute) }
	mk := func(n, ciRound int, decision string, reasons []string) *dispatch.Attempt {
		base := 10 * n
		jrec := &record.Record{Schema: record.Schema, ID: lagniappe.NewID(at(base + 3)), Primitive: "lagniappe", Action: "judge"}
		jrec.StartedAt, jrec.EndedAt, jrec.Engine = at(base+3), at(base+4), record.Engine{ID: "judge"}
		jrec.Subject = &record.Subject{Spec: "specs/a.md", Ref: "gumbo/" + id}
		jrec.Result = record.Result{Status: map[string]string{"approve": "ok", "veto": "vetoed"}[decision]}
		jrec.Verdict = &record.Verdict{Decision: decision, Reasons: reasons}
		jrec.Usage = &record.Usage{DurationSeconds: 60, Turns: 3, InputTokens: 98765431, OutputTokens: 98765432}
		checks := []record.CheckResult{{Command: checkCmd, ExitCode: 0, DurationSeconds: 2.5}}
		arec := &record.Record{Schema: record.Schema, ID: lagniappe.NewID(at(base + 1)), Primitive: "dispatch", Action: "author"}
		arec.StartedAt, arec.EndedAt, arec.Engine = at(base+1), at(base+5), record.Engine{ID: "author"}
		arec.Subject = &record.Subject{Spec: "specs/a.md", Ref: "gumbo/" + id}
		arec.Result, arec.Verdict, arec.Links = record.Result{Status: jrec.Result.Status}, jrec.Verdict, []string{jrec.ID}
		arec.Checks = &record.Checks{Hash: hash, Home: "separate", Results: checks}
		arec.Usage = &record.Usage{DurationSeconds: 120, Turns: 9, InputTokens: 98765433, OutputTokens: 98765434}
		arec.Budget = &record.Budget{Before: []record.BudgetEntry{{Pool: "p", Window: "5h", RemainingPct: &pct}}}
		status := map[string]string{"approve": "approved", "veto": "vetoed"}[decision]
		a := &dispatch.Attempt{N: n, Status: status, CIRound: ciRound, Checks: checks, Outputs: []string{"secret output"}}
		a.Reasons, a.Record, a.JudgeRec = reasons, arec, jrec
		return a
	}
	atts := []*dispatch.Attempt{
		mk(1, 0, "veto", []string{"REQ-X: the test is missing"}),
		mk(2, 0, "approve", nil),
		mk(3, 1, "approve", nil),
	}
	for _, a := range atts {
		for _, rec := range []*record.Record{a.Record, a.JudgeRec} {
			b, _ := json.MarshalIndent(rec, "", "  ")
			if err := os.WriteFile(filepath.Join(runDir, rec.ID+".json"), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	ci := []*dispatch.CIWait{
		{Round: 0, Outcome: "failed", Checks: []dispatch.CICheck{{Name: "build", Bucket: "fail", Link: "https://ci.example/1"}, {Name: "lint", Bucket: "pass"}}},
		{Round: 1, Outcome: "passed", Checks: []dispatch.CICheck{{Name: "build", Bucket: "pass"}, {Name: "lint", Bucket: "pass"}}},
	}
	c := dispatch.Config{Repo: repo, SpecPath: filepath.Join("specs", "a.md"), Author: eng("author"), Judge: eng("judge"), Issue: 5}
	r := &dispatch.Result{Code: dispatch.Ready, RunID: id, Base: strings.Repeat("c", 40), Branch: "gumbo/" + id,
		Worktree: filepath.Join(repo, ".gumbo", "worktrees", id), RunDir: runDir, Hash: hash, Attempts: atts,
		PRBase: "main", PR: prURL, PRReady: true, CI: ci}
	if err := os.WriteFile(filepath.Join(runDir, "evidence.md"), []byte(dispatch.Evidence(c, r)), 0o644); err != nil {
		t.Fatal(err)
	}
	if events {
		var evs []dispatch.Event
		add := func(e dispatch.Event) { evs = append(evs, e) }
		add(dispatch.Event{Kind: dispatch.EventStarted, Spec: "specs/a.md", Issue: 5})
		attempt := func(a *dispatch.Attempt) {
			add(dispatch.Event{Kind: dispatch.EventAuthor, Attempt: a.N, CIRound: a.CIRound, Record: a.Record.ID, Engine: "author"})
			add(dispatch.Event{Kind: dispatch.EventCheck, Attempt: a.N, CIRound: a.CIRound, Check: 1, Command: checkCmd})
			add(dispatch.Event{Kind: dispatch.EventJudge, Attempt: a.N, CIRound: a.CIRound, Engine: "judge"})
			add(dispatch.Event{Kind: dispatch.EventVerdict, Attempt: a.N, CIRound: a.CIRound, Record: a.JudgeRec.ID, Engine: "judge", Decision: a.JudgeRec.Verdict.Decision})
		}
		attempt(atts[0])
		attempt(atts[1])
		add(dispatch.Event{Kind: dispatch.EventPullRequest, PR: prURL})
		add(dispatch.Event{Kind: dispatch.EventCIWaitStart, Push: 1})
		add(dispatch.Event{Kind: dispatch.EventCIWaitEnd, Push: 1, Outcome: "failed"})
		attempt(atts[2])
		add(dispatch.Event{Kind: dispatch.EventCIWaitStart, Push: 2})
		add(dispatch.Event{Kind: dispatch.EventCIWaitEnd, Push: 2, Outcome: "passed"})
		add(dispatch.Event{Kind: dispatch.EventEnded, Outcome: "ready"})
		var b bytes.Buffer
		for i, e := range evs {
			e.Schema, e.At, e.Dispatch = dispatch.EventSchema, start.Add(time.Duration(i)*time.Second), id
			line, _ := json.Marshal(e)
			b.Write(append(line, '\n'))
		}
		if err := os.WriteFile(filepath.Join(runDir, dispatch.EventsFile), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return fixture{id: id, dir: runDir, attempts: atts}
}

// snapshot is every folder under dir, and every file with its contents and modification time.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// A folder by its name alone: Windows can report a folder's time from a stale listing.
		if d.IsDir() {
			out[p] = "folder"
			return nil
		}
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[p] = info.ModTime().String() + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// summarize is a step's kind with its key fields, for comparing in order.
func summarize(s Step) string {
	out := s.Kind
	if s.Attempt > 0 {
		out += fmt.Sprintf(" a%d", s.Attempt)
	}
	if s.CIRound > 0 {
		out += fmt.Sprintf(" ci%d", s.CIRound)
	}
	if s.Push > 0 {
		out += fmt.Sprintf(" push%d", s.Push)
	}
	if s.ExitCode != nil {
		out += fmt.Sprintf(" exit%d", *s.ExitCode)
	}
	for _, j := range s.Jobs {
		out += " " + j.Name + "=" + j.Result
	}
	for _, x := range []string{s.Decision, s.Outcome} {
		if x != "" {
			out += " " + x
		}
	}
	return out
}

var wantSteps = []string{
	"dispatch-started",
	"author-started a1", "check-started a1 exit0", "judge-started a1", "verdict a1 veto",
	"author-started a2", "check-started a2 exit0", "judge-started a2", "verdict a2 approve",
	"pull-request-opened", "ci-wait-started push1", "ci-wait-ended push1 build=fail lint=pass failed",
	"author-started a3 ci1", "check-started a3 ci1 exit0", "judge-started a3 ci1", "verdict a3 ci1 approve",
	"ci-wait-started push2", "ci-wait-ended push2 build=pass lint=pass passed",
	"dispatch-ended ready",
}

// checkDispatch checks what both kinds of feed share: the dispatch's facts, its actors, and that
// each step names the right actor and carries its check, verdict or CI results.
func checkDispatch(t *testing.T, d Dispatch, fx fixture) {
	t.Helper()
	if d.ID != fx.id || d.Spec != "specs/a.md" || d.Outcome != "ready" || d.Issue != 5 ||
		d.PullRequest == nil || d.PullRequest.URL != prURL || d.PullRequest.Number != 7 {
		t.Fatalf("dispatch facts: %+v %+v", d, d.PullRequest)
	}
	var got []string
	for _, s := range d.Steps {
		got = append(got, summarize(s))
	}
	if strings.Join(got, "\n") != strings.Join(wantSteps, "\n") {
		t.Fatalf("steps:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantSteps, "\n"))
	}

	// covers REQ-FED-006: each attempt's author and judge, named by their run records, then each
	// CI job by name.
	var actors []string
	for _, a := range d.Actors {
		actors = append(actors, fmt.Sprintf("%s %s %s %s %s %d", a.ID, a.Kind, a.Role, a.Engine, a.Record+a.Name, a.Attempt))
	}
	var want []string
	for _, a := range fx.attempts {
		want = append(want, fmt.Sprintf("%s agent author author %s %d", a.Record.ID, a.Record.ID, a.N),
			fmt.Sprintf("%s agent judge judge %s %d", a.JudgeRec.ID, a.JudgeRec.ID, a.N))
	}
	want = append(want, "ci:build check   build 0", "ci:lint check   lint 0")
	if strings.Join(actors, "\n") != strings.Join(want, "\n") {
		t.Fatalf("actors:\n%s\nwant:\n%s", strings.Join(actors, "\n"), strings.Join(want, "\n"))
	}

	// covers REQ-FED-006, REQ-FED-007: every step names its actor, a check's actor is its
	// attempt's author, and checks, verdicts and CI jobs carry their results.
	ids := map[string]bool{}
	for _, a := range d.Actors {
		ids[a.ID] = true
	}
	for _, s := range d.Steps {
		if s.Actor != "" && !ids[s.Actor] {
			t.Errorf("step %s names actor %q, which isn't listed", s.Kind, s.Actor)
		}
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
			if s.Actor != a.Record.ID || s.Command != checkCmd || s.Check != 1 || s.ExitCode == nil || *s.ExitCode != 0 ||
				s.Seconds == nil || *s.Seconds != 2.5 {
				t.Errorf("check step %d: %+v", s.Attempt, s)
			}
		case dispatch.EventJudge:
			if s.Actor != a.JudgeRec.ID {
				t.Errorf("judge-started %d: actor %q", s.Attempt, s.Actor)
			}
		case dispatch.EventVerdict:
			if s.Actor != a.JudgeRec.ID || s.Decision != a.JudgeRec.Verdict.Decision ||
				strings.Join(s.Reasons, ",") != strings.Join(a.JudgeRec.Verdict.Reasons, ",") {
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
}

// noLeaks fails if a feed holds allowance, usage, a local path or output.
func noLeaks(t *testing.T, out []byte, repo string) {
	t.Helper()
	text := string(out)
	for _, bad := range []string{repo, filepath.ToSlash(repo), "9876543", "secret output", "inputTokens", "outputTokens",
		"turns", "budget", "remainingPct", "usage", "worktree", "separate", `\\`} {
		if strings.Contains(text, bad) {
			t.Fatalf("the feed holds %q:\n%s", bad, text)
		}
	}
}

// SPEC-gumbo-feed SCN-003. Covers REQ-FED-005, REQ-FED-006, REQ-FED-007, REQ-FED-008.
func TestLocalFeed(t *testing.T) {
	repo := t.TempDir()
	fx := writeDispatch(t, repo, t0, true)
	runs := filepath.Join(repo, ".gumbo", "runs")
	before := snapshot(t, repo)

	out := printFeed(t, runs) // covers REQ-FED-008: no forge to ask; the run folders alone
	f := checkFeed(t, out)
	if f.Schema != Schema || f.Source != SourceRuns || len(f.Dispatches) != 1 {
		t.Fatalf("feed: %+v", f)
	}
	d := f.Dispatches[0]
	checkDispatch(t, d, fx)

	// covers REQ-FED-008: each step's time, from its event.
	for i, s := range d.Steps {
		if s.At == nil || s.Inferred || !s.At.Equal(t0.Add(time.Duration(i)*time.Second)) {
			t.Errorf("step %d (%s) has time %v, inferred %v", i, s.Kind, s.At, s.Inferred)
		}
	}
	noLeaks(t, out, repo)

	// covers REQ-FED-008: no file changed.
	after := snapshot(t, repo)
	for p, s := range after {
		if before[p] != s {
			t.Errorf("gumbo feed changed or made %s", p)
		}
	}
	if len(after) != len(before) {
		t.Errorf("gumbo feed removed a file")
	}
}

// SPEC-gumbo-feed. Covers REQ-FED-005, REQ-FED-008: dispatches in the order they started, one
// still running given the outcome running, and no dispatches when there are none.
func TestLocalFeedOrderRunningAndEmpty(t *testing.T) {
	repo := t.TempDir()
	runs := filepath.Join(repo, ".gumbo", "runs")
	for _, dir := range []string{runs, filepath.Join(repo, "none")} {
		out := printFeed(t, dir)
		if f := checkFeed(t, out); len(f.Dispatches) != 0 || !strings.Contains(string(out), `"dispatches": []`) {
			t.Fatalf("with no dispatches, the feed is:\n%s", out)
		}
	}

	later := writeDispatch(t, repo, t0.Add(time.Hour), true)
	earlier := writeDispatch(t, repo, t0, true)
	// A dispatch still running: it has started and its author has, but nothing has ended.
	id := lagniappe.NewID(t0.Add(2 * time.Hour))
	dir := filepath.Join(runs, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	for i, e := range []dispatch.Event{
		{Kind: dispatch.EventStarted, Spec: "specs/b.md"},
		{Kind: dispatch.EventTasks, Tasks: []string{"T1", "T2"}},
		{Kind: dispatch.EventAuthor, Attempt: 1, Task: "T1", Record: "0abcdefgh1234567", Engine: "author"},
	} {
		e.Schema, e.At, e.Dispatch = dispatch.EventSchema, t0.Add(2*time.Hour+time.Duration(i)*time.Second), id
		line, _ := json.Marshal(e)
		b.Write(append(line, '\n'))
	}
	if err := os.WriteFile(filepath.Join(dir, dispatch.EventsFile), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	// A folder with nothing of a dispatch in it isn't one.
	if err := os.MkdirAll(filepath.Join(runs, "notadispatch"), 0o755); err != nil {
		t.Fatal(err)
	}

	f := checkFeed(t, printFeed(t, runs))
	if len(f.Dispatches) != 3 || f.Dispatches[0].ID != earlier.id || f.Dispatches[1].ID != later.id || f.Dispatches[2].ID != id {
		t.Fatalf("dispatches out of order: %+v", f.Dispatches)
	}
	run := f.Dispatches[2]
	if run.Outcome != OutcomeRunning || run.Spec != "specs/b.md" || len(run.Steps) != 3 ||
		strings.Join(run.Steps[1].Tasks, ",") != "T1,T2" || run.Steps[2].Task != "T1" || run.Steps[2].Actor != "0abcdefgh1234567" {
		t.Fatalf("running dispatch: %+v", run)
	}
	if len(run.Actors) != 1 || run.Actors[0].Record != "0abcdefgh1234567" || run.Actors[0].Role != "author" || run.Actors[0].Kind != KindAgent {
		t.Fatalf("running dispatch's actors: %+v", run.Actors)
	}
}

// SPEC-gumbo-feed SCN-004. Covers REQ-FED-009.
func TestFeedWithoutEvents(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events string // "" means no events.jsonl
	}{
		{"no events file", ""},
		{"a line that doesn't parse", "{\"schema\":\"gumbo.dispatch-event/v0\",\"kind\":\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			fx := writeDispatch(t, repo, t0, false)
			if tc.events != "" {
				if err := os.WriteFile(filepath.Join(fx.dir, dispatch.EventsFile), []byte(tc.events), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out := printFeed(t, filepath.Join(repo, ".gumbo", "runs"))
			f := checkFeed(t, out)
			if len(f.Dispatches) != 1 {
				t.Fatalf("feed: %s", out)
			}
			d := f.Dispatches[0]
			checkDispatch(t, d, fx)
			noLeaks(t, out, repo)

			// Every time worked out is marked inferred; steps whose time can't be worked out have none.
			recs := map[string]*record.Record{}
			for _, a := range fx.attempts {
				recs[a.Record.ID], recs[a.JudgeRec.ID] = a.Record, a.JudgeRec
			}
			for _, s := range d.Steps {
				var want *time.Time
				switch s.Kind {
				case dispatch.EventStarted:
					tt := t0.Truncate(time.Millisecond)
					want = &tt
				case dispatch.EventAuthor, dispatch.EventJudge:
					want = &recs[s.Actor].StartedAt
				case dispatch.EventVerdict:
					want = &recs[s.Actor].EndedAt
				}
				switch {
				case s.Kind == dispatch.EventEnded:
					if s.At == nil || !s.Inferred {
						t.Errorf("dispatch-ended: time %v, inferred %v", s.At, s.Inferred)
					}
				case want == nil:
					if s.At != nil || s.Inferred {
						t.Errorf("%s has time %v, inferred %v; it can't be worked out", summarize(s), s.At, s.Inferred)
					}
				default:
					if s.At == nil || !s.At.Equal(*want) || !s.Inferred {
						t.Errorf("%s has time %v, inferred %v; want %v, inferred", summarize(s), s.At, s.Inferred, *want)
					}
				}
			}
		})
	}
}

// SPEC-gumbo-feed. Covers REQ-FED-009: with neither events nor evidence, the author records alone
// still give the attempts, in the order they started.
func TestFeedFromRecordsAlone(t *testing.T) {
	repo := t.TempDir()
	fx := writeDispatch(t, repo, t0, false)
	if err := os.Remove(filepath.Join(fx.dir, "evidence.md")); err != nil {
		t.Fatal(err)
	}
	f := checkFeed(t, printFeed(t, filepath.Join(repo, ".gumbo", "runs")))
	d := f.Dispatches[0]
	if d.Outcome != OutcomeRunning || d.Spec != "specs/a.md" || len(d.Actors) != 6 {
		t.Fatalf("dispatch: %+v", d)
	}
	var verdicts []string
	for _, s := range d.Steps {
		if s.Kind == dispatch.EventVerdict {
			verdicts = append(verdicts, fmt.Sprintf("a%d %s", s.Attempt, s.Decision))
		}
		if s.At != nil && !s.Inferred {
			t.Errorf("%s has a time not marked inferred", s.Kind)
		}
	}
	if strings.Join(verdicts, ",") != "a1 veto,a2 approve,a3 approve" {
		t.Fatalf("verdicts: %v", verdicts)
	}
}

// SPEC-gumbo-feed. Covers REQ-FED-005: the schema allows only what it names, at every level, and
// names nothing for allowance, budget, tokens, turns, local paths or output.
func TestFeedSchemaIsClosed(t *testing.T) {
	s := feedSchema(t)
	forbidden := regexp.MustCompile(`(?i)allowance|budget|token|turn|usage|remaining|path|dir|worktree|home|output|stdout|stderr|log`)
	var walk func(x any, at string)
	walk = func(x any, at string) {
		switch v := x.(type) {
		case map[string]any:
			if props, ok := v["properties"].(map[string]any); ok {
				if v["additionalProperties"] != false {
					t.Errorf("%s allows properties it doesn't name", at)
				}
				for k := range props {
					if forbidden.MatchString(k) {
						t.Errorf("%s names %q", at, k)
					}
				}
			}
			for k, y := range v {
				walk(y, at+"."+k)
			}
		case []any:
			for i, y := range v {
				walk(y, fmt.Sprintf("%s[%d]", at, i))
			}
		}
	}
	walk(s, "schema")

	// Every field the feed can write is in the schema, and the schema rejects what it doesn't name.
	code, secs := 1, 0.5
	now := time.Now().UTC()
	step := Step{Kind: dispatch.EventCIWaitEnd, At: &now, Inferred: true, Actor: "a", Attempt: 1, Task: "T1", CIRound: 1, Push: 1}
	step.Tasks, step.Check, step.Command, step.ExitCode, step.Seconds = []string{"T1"}, 1, "c", &code, &secs
	step.Decision, step.Reasons, step.Outcome = "veto", []string{"r"}, "passed"
	step.Jobs = []Job{{Name: "build", Result: "pass", Actor: "ci:build"}}
	actor := Actor{ID: "0abcdefgh", Kind: KindAgent, Role: "judge", Engine: "judge", Record: "0abcdefgh", Attempt: 1, Name: "x"}
	d0 := Dispatch{ID: "0abcdefgh", Spec: "specs/a.md", Outcome: "ready", Issue: 1, PullRequest: &PullRequest{Number: 2, URL: prURL}}
	d0.Actors, d0.Steps = []Actor{actor}, []Step{step}
	full := Feed{Schema: Schema, Source: SourceRuns, Dispatches: []Dispatch{d0}}
	b, _ := json.Marshal(full)
	var x map[string]any
	_ = json.Unmarshal(b, &x)
	v := validator{s}
	if err := v.conform(s, x, "feed"); err != nil {
		t.Fatalf("a full feed fails the schema: %v", err)
	}
	d := x["dispatches"].([]any)[0].(map[string]any)
	for _, extra := range []map[string]any{x, d, d["steps"].([]any)[0].(map[string]any), d["actors"].([]any)[0].(map[string]any)} {
		extra["tokens"] = 1
		if v.conform(s, x, "feed") == nil {
			t.Errorf("the schema accepts an unnamed property")
		}
		delete(extra, "tokens")
	}
}
