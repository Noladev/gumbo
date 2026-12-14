// Package record defines Gumbo's run record: the one format every primitive writes
// and the quota ledger reads. The published contract is schemas/run-record.v0.schema.json;
// this package mirrors it and validates the rules the schema states.
package record

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// Schema is the value of the "schema" field for this version.
const Schema = "gumbo.run-record/v0"

type Record struct {
	Schema    string    `json:"schema"`
	ID        string    `json:"id"`
	Primitive string    `json:"primitive"`
	Action    string    `json:"action"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Operator  *Operator `json:"operator,omitempty"`
	Engine    Engine    `json:"engine"`
	Subject   *Subject  `json:"subject,omitempty"`
	Budget    *Budget   `json:"budget,omitempty"`
	Usage     *Usage    `json:"usage,omitempty"`
	Result    Result    `json:"result"`
	Verdict   *Verdict  `json:"verdict,omitempty"`
	Checks    *Checks   `json:"checks,omitempty"`
	Links     []string  `json:"links,omitempty"`
}

type Operator struct {
	Handle string `json:"handle,omitempty"`
}

type Engine struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
}

type Subject struct {
	Repo  string `json:"repo,omitempty"`
	Ref   string `json:"ref,omitempty"`
	Issue string `json:"issue,omitempty"`
	Spec  string `json:"spec,omitempty"`
	Task  string `json:"task,omitempty"` // the spec's task, when built by task
	// Excluded lists the files of a diff that were left out of a review.
	Excluded []string `json:"excluded,omitempty"`
	// Rulings lists the rulings files a judge was given beside the spec, in the order given.
	Rulings []RulingsFile `json:"rulings,omitempty"`
}

// RulingsFile is one file of rulings made after the spec, and the SHA-256 of its contents.
type RulingsFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type Budget struct {
	Before []BudgetEntry `json:"before,omitempty"`
	After  []BudgetEntry `json:"after,omitempty"`
}

// BudgetEntry is one pool and window. RemainingPct is nil when the engine can't say.
type BudgetEntry struct {
	Pool         string     `json:"pool"`
	Window       string     `json:"window"`
	RemainingPct *float64   `json:"remainingPct"`
	ResetsAt     *time.Time `json:"resetsAt,omitempty"`
}

type Usage struct {
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
	Turns           int     `json:"turns,omitempty"`
	InputTokens     int     `json:"inputTokens,omitempty"`
	OutputTokens    int     `json:"outputTokens,omitempty"`
}

type Result struct {
	Status  string `json:"status"`
	Summary string `json:"summary,omitempty"`
}

// Checks is a run's receipt: what Gumbo itself ran after the agent finished.
type Checks struct {
	Hash string `json:"hash"` // SHA-256 of the check list locked at the start
	// Home says whether the checks ran with a home folder of their own ("separate") or with
	// the person's ("own").
	Home    string        `json:"home,omitempty"`
	Results []CheckResult `json:"results"`
}

type CheckResult struct {
	Command         string  `json:"command"`
	ExitCode        int     `json:"exitCode"`
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
}

type Verdict struct {
	Decision string   `json:"decision"`
	Reasons  []string `json:"reasons,omitempty"`
}

var (
	idPattern   = regexp.MustCompile(`^[0-9a-z]{8,64}$`)
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	statuses    = map[string]bool{"ok": true, "failed": true, "vetoed": true, "invalid": true, "error": true, "skipped": true}
	decisions   = map[string]bool{"approve": true, "veto": true}
	hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Parse decodes a record strictly: unknown fields are an error, as in the schema.
func Parse(data []byte) (*Record, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Record
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("decode run record: %w", err)
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return &r, nil
}

// Validate checks the rules the schema states that JSON decoding alone doesn't enforce.
func (r *Record) Validate() error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if r.Schema != Schema {
		add("schema must be %q, got %q", Schema, r.Schema)
	}
	if !idPattern.MatchString(r.ID) {
		add("id must be 8-64 lowercase letters or digits")
	}
	if !namePattern.MatchString(r.Primitive) {
		add("primitive must be a lowercase name")
	}
	if !namePattern.MatchString(r.Action) {
		add("action must be a lowercase name")
	}
	if r.StartedAt.IsZero() || r.EndedAt.IsZero() {
		add("startedAt and endedAt are required")
	} else if r.EndedAt.Before(r.StartedAt) {
		add("endedAt is before startedAt")
	}
	if r.Engine.ID == "" {
		add("engine.id is required (use \"none\" for runs without an agent)")
	}
	if !statuses[r.Result.Status] {
		add("result.status %q is not one of ok, failed, vetoed, invalid, error, skipped", r.Result.Status)
	}
	if r.Verdict != nil && !decisions[r.Verdict.Decision] {
		add("verdict.decision %q is not approve or veto", r.Verdict.Decision)
	}
	if r.Checks != nil {
		if !hashPattern.MatchString(r.Checks.Hash) {
			add("checks.hash must be a lowercase hex SHA-256")
		}
		if h := r.Checks.Home; h != "" && h != "separate" && h != "own" {
			add("checks.home %q is not separate or own", h)
		}
		for _, c := range r.Checks.Results {
			if c.Command == "" {
				add("check results need a command")
			}
			if c.DurationSeconds < 0 {
				add("check durationSeconds must not be negative")
			}
		}
	}
	if r.Budget != nil {
		for _, set := range [][]BudgetEntry{r.Budget.Before, r.Budget.After} {
			for _, e := range set {
				if e.Pool == "" || e.Window == "" {
					add("budget entries need pool and window")
				}
				if e.RemainingPct != nil && (*e.RemainingPct < 0 || *e.RemainingPct > 100) {
					add("budget remainingPct must be between 0 and 100")
				}
			}
		}
	}
	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

// ValidationError lists every problem found, not just the first.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	var b bytes.Buffer
	b.WriteString("invalid run record:")
	for _, p := range e.Problems {
		b.WriteString("\n  - ")
		b.WriteString(p)
	}
	return b.String()
}
