// Package feed builds the dispatch feed (SPEC-gumbo-feed): what each dispatch did, step by step,
// with the agents and CI jobs behind each step, for views such as the kitchen. The published
// contract is schemas/dispatch-feed.v0.schema.json. A feed names records, checks, verdicts and CI
// results, never allowance, usage, local paths or output, so any view of it is safe to show.
package feed

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/dispatch"
	"github.com/Noladev/gumbo/internal/record"
)

// Schema is the schema field of a feed.
const Schema = "gumbo.dispatch-feed/v0"

// Sources of a feed.
const (
	SourceRuns         = "runs"          // the local run folders (gumbo feed)
	SourcePullRequests = "pull-requests" // public pull requests alone (gumbo history --json)
)

// Actor kinds (REQ-FED-006).
const (
	KindAgent = "agent"
	KindCheck = "check"
)

// OutcomeRunning is the outcome of a dispatch that hasn't ended (REQ-FED-008).
const OutcomeRunning = "running"

// Feed is a list of dispatches in the order they started (REQ-FED-005).
type Feed struct {
	Schema     string     `json:"schema"`
	Source     string     `json:"source"`
	Dispatches []Dispatch `json:"dispatches"`
}

// Dispatch is one dispatch: who took part and what happened, in order.
type Dispatch struct {
	ID          string       `json:"id"`
	Spec        string       `json:"spec"`
	Outcome     string       `json:"outcome"`
	Issue       int          `json:"issue,omitempty"`
	PullRequest *PullRequest `json:"pullRequest,omitempty"`
	Actors      []Actor      `json:"actors"`
	Steps       []Step       `json:"steps"`
}

// PullRequest is the pull request a dispatch opened.
type PullRequest struct {
	Number int    `json:"number,omitempty"`
	URL    string `json:"url,omitempty"`
}

// Actor is an author or judge of an attempt (kind agent, named by its run record), or a CI job
// (kind check, named by the job's name) (REQ-FED-006).
type Actor struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Role    string `json:"role,omitempty"`    // agent: author or judge
	Engine  string `json:"engine,omitempty"`  // agent: its engine, where known
	Record  string `json:"record,omitempty"`  // agent: the run record that holds it
	Attempt int    `json:"attempt,omitempty"` // agent: the attempt it took part in
	Name    string `json:"name,omitempty"`    // check: the CI job's name
}

// Step is one thing that happened (REQ-FED-007). Every field but Kind is set only where the step
// has it.
type Step struct {
	Kind     string     `json:"kind"`
	At       *time.Time `json:"at,omitempty"`
	Inferred bool       `json:"inferred,omitempty"` // At was worked out from records, not an event
	Actor    string     `json:"actor,omitempty"`
	Attempt  int        `json:"attempt,omitempty"`
	Task     string     `json:"task,omitempty"`
	CIRound  int        `json:"ciRound,omitempty"`
	Push     int        `json:"push,omitempty"`
	Tasks    []string   `json:"tasks,omitempty"`
	Check    int        `json:"check,omitempty"`
	Command  string     `json:"command,omitempty"`
	ExitCode *int       `json:"exitCode,omitempty"`
	Seconds  *float64   `json:"seconds,omitempty"`
	Decision string     `json:"decision,omitempty"`
	Reasons  []string   `json:"reasons,omitempty"`
	Jobs     []Job      `json:"jobs,omitempty"`
	Outcome  string     `json:"outcome,omitempty"`
}

// Job is one CI job's result after a push.
type Job struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Actor  string `json:"actor"`
}

// AgentID and CheckID are the actor IDs steps refer to.
func AgentID(record string) string { return record }
func CheckID(name string) string   { return "ci:" + name }

// Write prints a feed as indented JSON.
func Write(w io.Writer, f *Feed) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// Local builds a feed from a runs directory alone (REQ-FED-008): one dispatch per run folder,
// in the order they started. It only reads; a missing directory is a feed with no dispatches.
func Local(runs string) (*Feed, error) {
	f := &Feed{Schema: Schema, Source: SourceRuns, Dispatches: []Dispatch{}}
	entries, err := os.ReadDir(runs)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	type started struct {
		d  Dispatch
		at time.Time
	}
	var all []started
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		d, at, ok, err := load(filepath.Join(runs, e.Name()), e.Name())
		if err != nil {
			return nil, err
		}
		if ok {
			all = append(all, started{d, at})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].at.Equal(all[j].at) {
			return all[i].at.Before(all[j].at)
		}
		return all[i].d.ID < all[j].d.ID
	})
	for _, s := range all {
		f.Dispatches = append(f.Dispatches, s.d)
	}
	return f, nil
}

// attempt is what the run folder says about one attempt.
type attempt struct {
	n       int
	task    string
	ciRound int
	author  string // run record IDs
	judge   string
	aEngine string
	jEngine string
}

// run is everything read from one run folder.
type run struct {
	id       string
	records  map[string]*record.Record
	events   []dispatch.Event
	eventsOK bool
	ev       *evidence
	evTime   time.Time // evidence.md's modification time
}

// load reads one run folder. ok is false when the folder holds nothing of a dispatch.
func load(dir, id string) (d Dispatch, start time.Time, ok bool, err error) {
	r := &run{id: id, records: map[string]*record.Record{}}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return d, start, false, err
	}
	var authors []*record.Record
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		rec, err := record.Parse(b)
		if err != nil {
			continue // not a valid run record: the feed shows only what it can trust
		}
		r.records[rec.ID] = rec
		if rec.Primitive == "dispatch" && rec.Action == "author" {
			authors = append(authors, rec)
		}
	}
	sort.SliceStable(authors, func(i, j int) bool { return authors[i].StartedAt.Before(authors[j].StartedAt) })
	r.events, r.eventsOK = readEvents(filepath.Join(dir, dispatch.EventsFile))
	if b, err := os.ReadFile(filepath.Join(dir, "evidence.md")); err == nil {
		r.ev = parseEvidence(string(b))
		if info, err := os.Stat(filepath.Join(dir, "evidence.md")); err == nil {
			r.evTime = info.ModTime().UTC()
		}
	}
	if !r.eventsOK && r.ev == nil && len(authors) == 0 {
		return d, start, false, nil
	}

	d = Dispatch{ID: id, Actors: []Actor{}, Steps: []Step{}}
	atts := r.attempts(authors)
	if r.eventsOK {
		d.Steps = r.stepsFromEvents(atts)
		start = r.events[0].At
	} else {
		d.Steps = r.stepsFromRecords(atts)
		if t, ok := idTime(id); ok {
			start = t
		} else if len(authors) > 0 {
			start = authors[0].StartedAt
		}
	}
	d.Actors = r.actors(atts)
	d.Spec, d.Issue, d.Outcome = r.spec(authors), r.issue(), r.outcome()
	if url := r.prURL(); url != "" {
		d.PullRequest = &PullRequest{URL: url, Number: prNumber(url)}
	}
	return d, start, true, nil
}

// readEvents reads events.jsonl strictly; ok is false when there's no file or a line doesn't
// parse, and then the feed is built from the records and evidence instead (REQ-FED-009).
func readEvents(path string) ([]dispatch.Event, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var out []dispatch.Event
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e dispatch.Event
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&e); err != nil || e.Schema != dispatch.EventSchema || e.Kind == "" || e.At.IsZero() {
			return nil, false
		}
		out = append(out, e)
	}
	if sc.Err() != nil || len(out) == 0 {
		return nil, false
	}
	return out, true
}

// attempts lists the dispatch's attempts in order, from its events, else its evidence, else its
// author records by start time.
func (r *run) attempts(authors []*record.Record) []*attempt {
	var out []*attempt
	byN := map[int]*attempt{}
	get := func(n int) *attempt {
		if byN[n] == nil {
			byN[n] = &attempt{n: n}
			out = append(out, byN[n])
		}
		return byN[n]
	}
	switch {
	case r.eventsOK:
		for _, e := range r.events {
			if e.Attempt == 0 {
				continue
			}
			a := get(e.Attempt)
			a.task, a.ciRound = e.Task, e.CIRound
			switch e.Kind {
			case dispatch.EventAuthor:
				a.author, a.aEngine = e.Record, e.Engine
			case dispatch.EventVerdict:
				a.judge, a.jEngine = e.Record, e.Engine
			case dispatch.EventJudge:
				a.jEngine = e.Engine
			}
		}
	case r.ev != nil && len(r.ev.attempts) > 0:
		for _, ea := range r.ev.attempts {
			a := get(ea.n)
			a.task, a.ciRound = ea.task, ea.ciRound
			if len(ea.records) > 0 {
				a.author = ea.records[0]
			}
			if len(ea.records) > 1 {
				a.judge = ea.records[1]
			}
		}
	default:
		for i, rec := range authors {
			a := get(i + 1)
			a.author = rec.ID
			if rec.Subject != nil {
				a.task = rec.Subject.Task
			}
		}
	}
	for _, a := range out {
		if rec := r.records[a.author]; rec != nil {
			if a.judge == "" {
				for _, l := range rec.Links {
					if _, ok := r.records[l]; ok {
						a.judge = l
						break
					}
				}
			}
			if a.aEngine == "" {
				a.aEngine = rec.Engine.ID
			}
		}
		if rec := r.records[a.judge]; rec != nil && a.jEngine == "" {
			a.jEngine = rec.Engine.ID
		}
		if a.aEngine == "" && r.ev != nil {
			a.aEngine = r.ev.author
		}
		if a.jEngine == "" && a.judge != "" && r.ev != nil {
			a.jEngine = r.ev.judge
		}
	}
	return out
}

// actors are each attempt's author and judge, then each CI job (REQ-FED-006).
func (r *run) actors(atts []*attempt) []Actor {
	out := []Actor{}
	for _, a := range atts {
		if a.author != "" {
			out = append(out, Actor{ID: AgentID(a.author), Kind: KindAgent, Role: "author", Engine: a.aEngine, Record: a.author, Attempt: a.n})
		}
		if a.judge != "" {
			out = append(out, Actor{ID: AgentID(a.judge), Kind: KindAgent, Role: "judge", Engine: a.jEngine, Record: a.judge, Attempt: a.n})
		}
	}
	if r.ev != nil {
		seen := map[string]bool{}
		for _, w := range r.ev.ci {
			for _, j := range w.jobs {
				if !seen[j.name] {
					seen[j.name] = true
					out = append(out, Actor{ID: CheckID(j.name), Kind: KindCheck, Name: j.name})
				}
			}
		}
	}
	return out
}

func find(atts []*attempt, n int) *attempt {
	for _, a := range atts {
		if a.n == n {
			return a
		}
	}
	return &attempt{n: n}
}

// checkStep is a locked check's step, with its result from the author's record where there is
// one; its actor is its attempt's author (REQ-FED-006, REQ-FED-007).
func (r *run) checkStep(a *attempt, i int, command string) Step {
	s := Step{Kind: dispatch.EventCheck, Actor: a.author, Attempt: a.n, Task: a.task, CIRound: a.ciRound, Check: i + 1, Command: command}
	if rec := r.records[a.author]; rec != nil && rec.Checks != nil && i < len(rec.Checks.Results) {
		res := rec.Checks.Results[i]
		if command == "" || res.Command == command {
			code, secs := res.ExitCode, res.DurationSeconds
			s.Command, s.ExitCode, s.Seconds = res.Command, &code, &secs
		}
	}
	return s
}

// verdict fills a verdict step's decision and reasons from the judge's record.
func (r *run) verdict(s *Step, a *attempt) {
	s.Actor = a.judge
	s.Decision = "none"
	if rec := r.records[a.judge]; rec != nil && rec.Verdict != nil {
		s.Decision, s.Reasons = rec.Verdict.Decision, rec.Verdict.Reasons
	}
}

// jobs are the CI jobs the evidence lists after a push (1-based).
func (r *run) jobs(push int) []Job {
	if r.ev == nil || push < 1 || push > len(r.ev.ci) {
		return nil
	}
	var out []Job
	for _, j := range r.ev.ci[push-1].jobs {
		out = append(out, Job{Name: j.name, Result: j.result, Actor: CheckID(j.name)})
	}
	return out
}

// stepsFromEvents is one step per event, each with its time (REQ-FED-007, REQ-FED-008).
func (r *run) stepsFromEvents(atts []*attempt) []Step {
	steps := []Step{}
	for _, e := range r.events {
		at := e.At.UTC()
		s := Step{Kind: e.Kind, At: &at, Attempt: e.Attempt, Task: e.Task, CIRound: e.CIRound, Push: e.Push}
		a := find(atts, e.Attempt)
		switch e.Kind {
		case dispatch.EventTasks:
			s.Tasks = e.Tasks
		case dispatch.EventAuthor:
			s.Actor = e.Record
		case dispatch.EventCheck:
			c := r.checkStep(a, e.Check-1, e.Command)
			c.At, c.Push = s.At, s.Push
			s = c
		case dispatch.EventJudge:
			s.Actor = a.judge
		case dispatch.EventVerdict:
			r.verdict(&s, a)
			s.Actor, s.Decision = e.Record, e.Decision
		case dispatch.EventCIWaitEnd:
			s.Outcome, s.Jobs = e.Outcome, r.jobs(e.Push)
		case dispatch.EventEnded:
			s.Outcome = e.Outcome
		}
		steps = append(steps, s)
	}
	return steps
}

// stepsFromRecords works the steps out from the run records and evidence.md, for a dispatch
// with no events.jsonl or one that doesn't parse. Each time worked out is marked inferred, and a
// step whose time can't be worked out has none (REQ-FED-009).
func (r *run) stepsFromRecords(atts []*attempt) []Step {
	steps := []Step{}
	inferred := func(t time.Time) (*time.Time, bool) {
		if t.IsZero() {
			return nil, false
		}
		t = t.UTC()
		return &t, true
	}
	start := Step{Kind: dispatch.EventStarted}
	if t, ok := idTime(r.id); ok {
		start.At, start.Inferred = inferred(t)
	}
	steps = append(steps, start)

	addAttempt := func(a *attempt) {
		s := Step{Kind: dispatch.EventAuthor, Actor: a.author, Attempt: a.n, Task: a.task, CIRound: a.ciRound}
		if rec := r.records[a.author]; rec != nil {
			s.At, s.Inferred = inferred(rec.StartedAt)
			steps = append(steps, s)
			if rec.Checks != nil {
				for i, c := range rec.Checks.Results {
					steps = append(steps, r.checkStep(a, i, c.Command))
				}
			}
		} else {
			steps = append(steps, s)
		}
		if a.judge == "" {
			return
		}
		j := Step{Kind: dispatch.EventJudge, Actor: a.judge, Attempt: a.n, Task: a.task, CIRound: a.ciRound}
		v := Step{Kind: dispatch.EventVerdict, Attempt: a.n, Task: a.task, CIRound: a.ciRound}
		r.verdict(&v, a)
		if rec := r.records[a.judge]; rec != nil {
			j.At, j.Inferred = inferred(rec.StartedAt)
			v.At, v.Inferred = inferred(rec.EndedAt)
		}
		steps = append(steps, j, v)
	}
	for _, a := range atts {
		if a.ciRound == 0 {
			addAttempt(a)
		}
	}
	if r.ev != nil && r.ev.prURL != "" {
		steps = append(steps, Step{Kind: dispatch.EventPullRequest})
	}
	if r.ev != nil {
		for i, w := range r.ev.ci {
			push := i + 1
			steps = append(steps, Step{Kind: dispatch.EventCIWaitStart, Push: push},
				Step{Kind: dispatch.EventCIWaitEnd, Push: push, Outcome: w.outcome, Jobs: r.jobs(push)})
			for _, a := range atts {
				if a.ciRound == push {
					addAttempt(a)
				}
			}
		}
	}
	if r.ev != nil && r.ev.state != "" {
		end := Step{Kind: dispatch.EventEnded, Outcome: r.ev.state}
		end.At, end.Inferred = inferred(r.evTime)
		steps = append(steps, end)
	}
	return steps
}

// outcome is how the dispatch ended, or running (REQ-FED-008).
func (r *run) outcome() string {
	if r.eventsOK {
		for i := len(r.events) - 1; i >= 0; i-- {
			if r.events[i].Kind == dispatch.EventEnded && r.events[i].Outcome != "" {
				return r.events[i].Outcome
			}
		}
	}
	if r.ev != nil && r.ev.state != "" {
		return r.ev.state
	}
	return OutcomeRunning
}

func (r *run) spec(authors []*record.Record) string {
	for _, e := range r.events {
		if e.Kind == dispatch.EventStarted && e.Spec != "" {
			return e.Spec
		}
	}
	if r.ev != nil && r.ev.spec != "" {
		return r.ev.spec
	}
	for _, a := range authors {
		if a.Subject != nil && a.Subject.Spec != "" {
			return a.Subject.Spec
		}
	}
	return ""
}

func (r *run) issue() int {
	for _, e := range r.events {
		if e.Kind == dispatch.EventStarted && e.Issue > 0 {
			return e.Issue
		}
	}
	if r.ev != nil {
		return r.ev.issue
	}
	return 0
}

func (r *run) prURL() string {
	for _, e := range r.events {
		if e.Kind == dispatch.EventPullRequest && e.PR != "" {
			return e.PR
		}
	}
	if r.ev != nil {
		return r.ev.prURL
	}
	return ""
}

var prNumberRe = regexp.MustCompile(`/pull/(\d+)\b`)

func prNumber(url string) int {
	if m := prNumberRe.FindStringSubmatch(url); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// idTime is when a dispatch's id was made: its first nine characters are the milliseconds since
// 1970 in base 36.
func idTime(id string) (time.Time, bool) {
	if len(id) < 9 {
		return time.Time{}, false
	}
	ms, err := strconv.ParseInt(id[:9], 36, 64)
	if err != nil || ms <= 0 {
		return time.Time{}, false
	}
	return time.UnixMilli(ms).UTC(), true
}

// evidence is what a dispatch's evidence.md says.
type evidence struct {
	state    string // ready or not ready
	spec     string
	issue    int
	prURL    string
	author   string
	judge    string
	attempts []evAttempt
	ci       []evCI
}

type evAttempt struct {
	n       int
	task    string
	ciRound int
	records []string // the author's record, then the judge's
}

type evCI struct {
	outcome string
	jobs    []evJob
}

type evJob struct{ name, result string }

var (
	evHead     = regexp.MustCompile(`^# Dispatch \S+: (.*)$`)
	evSpec     = regexp.MustCompile("^- Spec: `(.*)`$")
	evEngines  = regexp.MustCompile(`^- Author: (\S+); judge: (\S+)$`)
	evPR       = regexp.MustCompile(`^- Pull request: (\S+)`)
	evCloses   = regexp.MustCompile(`^- Closes #(\d+)\b`)
	evAttemptH = regexp.MustCompile(`^## Attempt (\d+)(?: \((.*)\))?: .*$`)
	evCIRound  = regexp.MustCompile(`^CI round (\d+)$`)
	evRecords  = regexp.MustCompile(`^Run records:`)
	evRecordID = regexp.MustCompile("`([0-9a-z]{8,64})\\.json`")
	evCIHead   = regexp.MustCompile(`^## CI after push (\d+): (.*)$`)
	evLink     = regexp.MustCompile(`^\[(.*)\]\((.*)\)$`)
)

// parseEvidence reads the evidence file dispatch.Evidence writes.
func parseEvidence(text string) *evidence {
	ev := &evidence{}
	var att *evAttempt
	var ci *evCI
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, " \t")
		switch {
		case evHead.MatchString(line) && ev.state == "":
			state := evHead.FindStringSubmatch(line)[1]
			if strings.HasPrefix(state, "NOT READY") {
				ev.state = "not ready"
			} else if strings.HasPrefix(state, "READY") {
				ev.state = "ready"
			}
		case evAttemptH.MatchString(line):
			m := evAttemptH.FindStringSubmatch(line)
			n, _ := strconv.Atoi(m[1])
			ev.attempts = append(ev.attempts, evAttempt{n: n})
			att, ci = &ev.attempts[len(ev.attempts)-1], nil
			if c := evCIRound.FindStringSubmatch(m[2]); c != nil {
				att.ciRound, _ = strconv.Atoi(c[1])
			} else {
				att.task = m[2]
			}
		case evCIHead.MatchString(line):
			m := evCIHead.FindStringSubmatch(line)
			ev.ci = append(ev.ci, evCI{outcome: m[2]})
			att, ci = nil, &ev.ci[len(ev.ci)-1]
		case att == nil && ci == nil:
			if m := evSpec.FindStringSubmatch(line); m != nil && ev.spec == "" {
				ev.spec = m[1]
			} else if m := evEngines.FindStringSubmatch(line); m != nil {
				ev.author, ev.judge = m[1], m[2]
			} else if m := evPR.FindStringSubmatch(line); m != nil {
				ev.prURL = m[1]
			} else if m := evCloses.FindStringSubmatch(line); m != nil {
				ev.issue, _ = strconv.Atoi(m[1])
			}
		case att != nil && evRecords.MatchString(line):
			for _, m := range evRecordID.FindAllStringSubmatch(line, -1) {
				att.records = append(att.records, m[1])
			}
		case ci != nil && strings.HasPrefix(line, "| ") && strings.HasSuffix(line, " |"):
			inner := strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |")
			i := strings.LastIndex(inner, " | ")
			if i < 0 {
				continue
			}
			name, result := strings.TrimSpace(inner[:i]), strings.TrimSpace(inner[i+3:])
			if name == "CI check" && result == "Result" {
				continue
			}
			if m := evLink.FindStringSubmatch(name); m != nil {
				name = m[1]
			}
			name = strings.ReplaceAll(name, `\|`, "|")
			if name != "" && result != "" {
				ci.jobs = append(ci.jobs, evJob{name: name, result: result})
			}
		}
	}
	return ev
}
