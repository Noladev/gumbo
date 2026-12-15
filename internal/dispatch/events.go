package dispatch

// Dispatch events (SPEC-gumbo-feed): one JSON line in the run folder's events.jsonl at each point
// a view such as the kitchen draws. The published contract is
// schemas/dispatch-event.v0.schema.json. An event names what happened and which record it
// belongs to, never allowance, usage, local paths or output (REQ-FED-002), and a failure to
// write one never changes the dispatch (REQ-FED-003).

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// EventsFile is the events file in a dispatch's run folder.
const EventsFile = "events.jsonl"

// EventSchema is the schema field of every event line.
const EventSchema = "gumbo.dispatch-event/v0"

// Event kinds (REQ-FED-001).
const (
	EventStarted      = "dispatch-started"
	EventTasks        = "tasks-listed"
	EventAuthor       = "author-started"
	EventCheck        = "check-started"
	EventJudge        = "judge-started"
	EventVerdict      = "verdict"
	EventPullRequest  = "pull-request-opened"
	EventCIWaitStart  = "ci-wait-started"
	EventCIWaitEnd    = "ci-wait-ended"
	EventEnded        = "dispatch-ended"
	decisionNoVerdict = "none"
)

// Event is one line of events.jsonl. Every field but the first four is set only where the event
// has it.
type Event struct {
	Schema   string    `json:"schema"`
	At       time.Time `json:"at"`
	Dispatch string    `json:"dispatch"`
	Kind     string    `json:"kind"`
	Attempt  int       `json:"attempt,omitempty"`
	Task     string    `json:"task,omitempty"`
	CIRound  int       `json:"ciRound,omitempty"`
	Push     int       `json:"push,omitempty"`     // the CI wait after this push (1-based)
	Record   string    `json:"record,omitempty"`   // the run record that holds the author or judge
	Engine   string    `json:"engine,omitempty"`   // the author's or judge's engine
	Spec     string    `json:"spec,omitempty"`     // relative to the repository, with forward slashes
	Issue    int       `json:"issue,omitempty"`    // the issue the dispatch works
	Tasks    []string  `json:"tasks,omitempty"`    // the task IDs still to build, in order
	Check    int       `json:"check,omitempty"`    // which locked check (1-based)
	Command  string    `json:"command,omitempty"`  // the locked check's command, as committed
	Decision string    `json:"decision,omitempty"` // approve, veto, or none when the judge gave no verdict
	PR       string    `json:"pullRequest,omitempty"`
	Outcome  string    `json:"outcome,omitempty"` // a CI wait's or the dispatch's
}

// writeEventLine appends one line to the events file; tests replace it to make appending fail.
var writeEventLine = func(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(line); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// events appends a dispatch's events. A zero value (no run folder yet) appends nothing.
type events struct {
	path   string
	id     string
	log    io.Writer
	failed bool // a note was printed already
}

func newEvents(runDir, id string, log io.Writer) *events {
	return &events{path: filepath.Join(runDir, EventsFile), id: id, log: log}
}

// emit appends e, with the time, the schema and the dispatch's id. If that fails it prints a
// note once and carries on (REQ-FED-003).
func (ev *events) emit(e Event) {
	if ev == nil || ev.path == "" {
		return
	}
	e.Schema, e.At, e.Dispatch = EventSchema, time.Now().UTC(), ev.id
	b, err := json.Marshal(e)
	if err == nil {
		err = writeEventLine(ev.path, append(b, '\n'))
	}
	if err != nil && !ev.failed {
		ev.failed = true
		fmt.Fprintf(ev.log, "note: appending to %s failed, so this dispatch's events are incomplete: %v\n", EventsFile, err)
	}
}
