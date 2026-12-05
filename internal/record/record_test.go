package record

import (
	"errors"
	"strings"
	"testing"
)

const valid = `{
  "schema": "gumbo.run-record/v0",
  "id": "01jz8k3m4n5p6q7r",
  "primitive": "lagniappe",
  "action": "judge",
  "startedAt": "2026-12-05T10:00:00Z",
  "endedAt": "2026-12-05T10:00:19Z",
  "operator": {"handle": "someone"},
  "engine": {"id": "antigravity", "model": "gemini-4-neon-medium"},
  "subject": {"repo": "owner/repo", "spec": "specs/example.md"},
  "budget": {"before": [{"pool": "gemini", "window": "5h", "remainingPct": 99}],
             "after": [{"pool": "claude", "window": "weekly", "remainingPct": null}]},
  "usage": {"durationSeconds": 19.1, "turns": 2},
  "result": {"status": "vetoed", "summary": "Adds an unrequested function."},
  "verdict": {"decision": "veto", "reasons": ["mul() is out of scope"]}
}`

func TestParseValid(t *testing.T) {
	r, err := Parse([]byte(valid))
	if err != nil {
		t.Fatalf("valid record rejected: %v", err)
	}
	if r.Verdict.Decision != "veto" || r.Budget.After[0].RemainingPct != nil {
		t.Fatalf("unexpected decode: %+v", r)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]struct{ from, to, want string }{
		"unknown field":    {`"action": "judge",`, `"action": "judge", "email": "x@y",`, "unknown field"},
		"wrong schema":     {`gumbo.run-record/v0`, `gumbo.run-record/v9`, "schema must be"},
		"bad status":       {`"status": "vetoed"`, `"status": "great"`, "result.status"},
		"bad decision":     {`"decision": "veto"`, `"decision": "maybe"`, "verdict.decision"},
		"time travel":      {`10:00:19Z`, `09:00:00Z`, "endedAt is before"},
		"missing engine":   {`"id": "antigravity", `, `"id": "", `, "engine.id"},
		"pct out of range": {`"remainingPct": 99`, `"remainingPct": 120`, "between 0 and 100"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(valid, c.from, c.to, 1)
			if doc == valid {
				t.Fatalf("test setup: %q not found", c.from)
			}
			_, err := Parse([]byte(doc))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestValidationErrorListsEverything(t *testing.T) {
	err := (&Record{}).Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Problems) < 5 {
		t.Fatalf("want several problems at once, got %v", err)
	}
}
