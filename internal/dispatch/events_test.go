package dispatch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
)

// eventSchema reads the published event schema.
func eventSchema(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "schemas", "dispatch-event.v0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("the event schema isn't JSON: %v", err)
	}
	return s
}

// conform checks v against the parts of JSON Schema the published schemas use: type, const, enum,
// required, properties, additionalProperties, items, pattern, minLength, minimum and date-time.
func conform(s map[string]any, v any, at string) error {
	if c, ok := s["const"]; ok && fmt.Sprint(c) != fmt.Sprint(v) {
		return fmt.Errorf("%s: %v isn't %v", at, v, c)
	}
	if e, ok := s["enum"].([]any); ok {
		found := false
		for _, x := range e {
			found = found || x == v
		}
		if !found {
			return fmt.Errorf("%s: %v isn't one of %v", at, v, e)
		}
	}
	switch s["type"] {
	case "object":
		m, ok := v.(map[string]any)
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
		for k, x := range m {
			p, ok := props[k]
			if !ok {
				if s["additionalProperties"] == false {
					return fmt.Errorf("%s: %s isn't allowed", at, k)
				}
				continue
			}
			if err := conform(p.(map[string]any), x, at+"."+k); err != nil {
				return err
			}
		}
	case "array":
		a, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s: not an array", at)
		}
		for i, x := range a {
			if err := conform(s["items"].(map[string]any), x, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case "string":
		str, ok := v.(string)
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
	case "integer":
		n, ok := v.(float64)
		if !ok || n != float64(int64(n)) {
			return fmt.Errorf("%s: not an integer", at)
		}
		if m, ok := s["minimum"].(float64); ok && n < m {
			return fmt.Errorf("%s: below %v", at, m)
		}
	}
	return nil
}

// readEvents reads a run folder's events.jsonl, checking every line against the schema.
func readEvents(t *testing.T, runDir string) []Event {
	t.Helper()
	schema := eventSchema(t)
	f, err := os.Open(filepath.Join(runDir, EventsFile))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var v any
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("line %d isn't JSON: %v", len(out)+1, err)
		}
		if err := conform(schema, v, "event"); err != nil {
			t.Fatalf("line %d fails the event schema: %v\n%s", len(out)+1, err, sc.Text())
		}
		var e Event
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// summary is an event's kind with its attempt, task and other key, for comparing in order.
func summary(e Event) string {
	s := e.Kind
	if e.Attempt > 0 {
		s += fmt.Sprintf(" a%d", e.Attempt)
	}
	if e.Task != "" {
		s += " " + e.Task
	}
	if e.CIRound > 0 {
		s += fmt.Sprintf(" ci%d", e.CIRound)
	}
	if e.Push > 0 {
		s += fmt.Sprintf(" push%d", e.Push)
	}
	for _, x := range []string{strings.Join(e.Tasks, ","), e.Decision, e.Outcome} {
		if x != "" {
			s += " " + x
		}
	}
	return s
}

// SPEC-gumbo-feed SCN-001. Covers REQ-FED-001, REQ-FED-002, REQ-FED-004.
func TestDispatchEvents(t *testing.T) {
	dir := tasksRepo(t, "ok")
	author := taskAuthor(true)
	judge := &fake{id: "judge"}
	judge.do = func(n int, _ engine.Request) error { // approve T1, veto T2 twice
		judge.verdict = approve
		if n > 1 {
			judge.verdict = `{"decision":"veto","reasons":["REQ-X: T2 is missing"],"notes":[]}`
		}
		return nil
	}
	r := dispatch(t, dir, author, judge, 0)
	if r.Code != NotReady || len(r.Attempts) != 3 {
		t.Fatalf("code %d, attempts %d, refused %q", r.Code, len(r.Attempts), r.Refused)
	}

	evs := readEvents(t, r.RunDir)
	var got []string
	for _, e := range evs {
		got = append(got, summary(e))
		if e.Dispatch != r.RunID || e.At.IsZero() {
			t.Fatalf("event without its dispatch or time: %+v", e)
		}
	}
	want := []string{
		"dispatch-started", "tasks-listed T1,T2",
		"author-started a1 T1", "check-started a1 T1", "judge-started a1 T1", "verdict a1 T1 approve",
		"author-started a2 T2", "check-started a2 T2", "judge-started a2 T2", "verdict a2 T2 veto",
		"author-started a3 T2", "check-started a3 T2", "judge-started a3 T2", "verdict a3 T2 veto",
		"dispatch-ended not ready",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for i, e := range evs {
		if i > 0 && e.At.Before(evs[i-1].At) {
			t.Fatalf("event %d is earlier than the one before it", i+1)
		}
	}
	if evs[0].Spec != "specs/a.md" || evs[2].Record != r.Attempts[0].Record.ID || evs[5].Record != r.Attempts[0].JudgeRec.ID ||
		evs[3].Command != passCheck || evs[3].Check != 1 || evs[2].Engine != "author" || evs[5].Engine != "judge" {
		t.Fatalf("events don't name their spec, records, engines or checks: %+v", evs)
	}

	// No usage, no paths, no output (REQ-FED-002).
	raw, _ := os.ReadFile(filepath.Join(r.RunDir, EventsFile))
	text := string(raw)
	for _, bad := range []string{dir, filepath.ToSlash(dir), r.Worktree, filepath.ToSlash(r.Worktree), r.RunDir,
		"REQ-X", "done", "inputTokens", "outputTokens", "turns", "budget", "remainingPct", "usage"} {
		if strings.Contains(text, bad) {
			t.Fatalf("events.jsonl holds %q:\n%s", bad, text)
		}
	}
	if strings.Contains(strings.ToLower(text), "home") || strings.Contains(text, `\\`) {
		t.Fatalf("events.jsonl holds a path:\n%s", text)
	}
}

// SPEC-gumbo-feed. Covers REQ-FED-001: a pull request and its CI waits leave events too.
func TestDispatchEventsPR(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	withOrigin(t, dir)
	forge := &fakeForge{ci: func(push int) []CICheck {
		if push == 1 {
			return failing(push)
		}
		return passing(push)
	}}
	author := &fake{id: "author", do: func(n int, req engine.Request) error {
		if n == 1 {
			return writes("pass.txt")(n, req)
		}
		return writes("fix.txt")(n, req)
	}}
	r := prDispatch(t, dir, "", author, forge)
	if r.Code != Ready {
		t.Fatalf("code %d, notices %v", r.Code, r.Notices)
	}
	var got []string
	evs := readEvents(t, r.RunDir)
	for _, e := range evs {
		got = append(got, summary(e))
	}
	want := []string{
		"dispatch-started",
		"author-started a1", "check-started a1", "judge-started a1", "verdict a1 approve",
		"pull-request-opened", "ci-wait-started push1", "ci-wait-ended push1 failed",
		"author-started a2 ci1", "check-started a2 ci1", "judge-started a2 ci1", "verdict a2 ci1 approve",
		"ci-wait-started push2", "ci-wait-ended push2 passed",
		"dispatch-ended ready",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if evs[5].PR != r.PR {
		t.Fatalf("pull-request-opened names %q, not %q", evs[5].PR, r.PR)
	}
}

// SPEC-gumbo-feed SCN-002. Covers REQ-FED-003.
func TestDispatchEventsCantBeWritten(t *testing.T) {
	old := writeEventLine
	t.Cleanup(func() { writeEventLine = old })
	tries := 0
	writeEventLine = func(string, []byte) error {
		tries++
		return errors.New("disk full")
	}

	dir := repo(t, passCheck+"\n")
	var log bytes.Buffer
	r, err := Run(context.Background(), Config{Repo: dir, SpecPath: "specs/a.md", Log: &log,
		Author: &fake{id: "author", do: writes("pass.txt")}, Judge: &fake{id: "judge", verdict: approve}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Code != Ready || len(r.Attempts) != 1 || r.Attempts[0].Status != "approved" || tries < 2 {
		t.Fatalf("code %d, attempts %d, tries %d", r.Code, len(r.Attempts), tries)
	}
	if n := strings.Count(log.String(), "note: appending to "+EventsFile+" failed"); n != 1 {
		t.Fatalf("want one note about the events file, got %d:\n%s", n, log.String())
	}
	if _, err := os.Stat(r.Evidence); err != nil {
		t.Fatalf("no evidence: %v", err)
	}
}

// SPEC-gumbo-feed. Covers REQ-FED-004: the schema allows only what it names, and names nothing
// for allowance, usage, paths or output.
func TestEventSchemaIsClosed(t *testing.T) {
	s := eventSchema(t)
	if s["additionalProperties"] != false {
		t.Fatal("the event schema allows properties it doesn't name")
	}
	props := s["properties"].(map[string]any)
	var names []string
	for k := range props {
		names = append(names, k)
		for _, bad := range []string{"allowance", "budget", "remaining", "token", "turn", "usage", "path", "dir", "worktree", "output", "log", "stdout", "stderr", "reason"} {
			if strings.Contains(strings.ToLower(k), bad) {
				t.Errorf("the event schema names %q", k)
			}
		}
	}
	sort.Strings(names)

	// Every field Event can write is in the schema, and the schema rejects what it doesn't name.
	b, _ := json.Marshal(Event{Schema: EventSchema, At: time.Now().UTC(), Dispatch: "0abcdefgh", Kind: EventVerdict,
		Attempt: 1, Task: "T1", CIRound: 1, Push: 1, Record: "0abcdefgh", Engine: "e", Spec: "s", Issue: 1, Tasks: []string{"T1"},
		Check: 1, Command: "c", Decision: "veto", PR: "u", Outcome: "failed"})
	var full map[string]any
	json.Unmarshal(b, &full)
	if err := conform(s, full, "event"); err != nil {
		t.Fatalf("a full event fails the schema (names %v): %v", names, err)
	}
	for _, extra := range []string{"turns", "inputTokens", "budget", "worktree", "output"} {
		full[extra] = 1
		if err := conform(s, full, "event"); err == nil {
			t.Errorf("the schema accepts %q", extra)
		}
		delete(full, extra)
	}
}
