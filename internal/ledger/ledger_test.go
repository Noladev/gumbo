package ledger

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/record"
)

var (
	now    = time.Now().UTC()
	reset1 = now.Add(2 * time.Hour).Truncate(time.Second)
	reset2 = now.Add(7 * time.Hour).Truncate(time.Second)
)

func pct(v float64) *float64 { return &v }

func run(id, eng, spec string, started time.Time, status string, before, after float64, resetBefore, resetAfter time.Time) *record.Record {
	r := &record.Record{
		Schema: record.Schema, ID: id, Primitive: "lagniappe", Action: "spec-review",
		StartedAt: started, EndedAt: started.Add(90 * time.Second),
		Engine: record.Engine{ID: eng}, Result: record.Result{Status: status},
		Usage: &record.Usage{DurationSeconds: 90, InputTokens: 1000, OutputTokens: 200},
		Budget: &record.Budget{
			Before: []record.BudgetEntry{{Pool: "Gemini Models", Window: "5h", RemainingPct: pct(before), ResetsAt: &resetBefore}},
			After:  []record.BudgetEntry{{Pool: "Gemini Models", Window: "5h", RemainingPct: pct(after), ResetsAt: &resetAfter}},
		},
	}
	if spec != "" {
		r.Subject = &record.Subject{Spec: spec}
	}
	return r
}

// SPEC-gumbo-ledger SCN-004. Covers REQ-LED-001, REQ-LED-002, REQ-LED-003, REQ-LED-004, REQ-LED-005, REQ-LED-006.
func TestLedger(t *testing.T) {
	dir := t.TempDir()
	recs := []*record.Record{
		run("aaaaaaaa01", "antigravity", "specs/a.md", now.Add(-2*time.Hour), "ok", 80, 75, reset1, reset1),
		run("aaaaaaaa02", "antigravity", "specs/a.md", now.Add(-time.Hour), "vetoed", 75, 72, reset1, reset1),
		// The window reset during this run, so its use can't be read and isn't counted.
		run("aaaaaaaa03", "antigravity", "specs/b.md", now.Add(-30*time.Minute), "ok", 10, 98, reset1, reset2),
		// Last month: outside --since.
		run("aaaaaaaa04", "antigravity", "specs/a.md", now.Add(-30*24*time.Hour), "ok", 90, 50, reset1, reset1),
	}
	for _, r := range recs {
		data, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(dir, r.ID+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte(`{"schema":"nope"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	l, err := Load(dir, now.Add(-168*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ag := l.ByEngine["antigravity"]
	if ag == nil || ag.Runs != 3 || ag.Seconds != 270 || ag.Tokens != 3600 || ag.Statuses["ok"] != 2 || ag.Statuses["vetoed"] != 1 {
		t.Fatalf("by engine = %+v", ag)
	}
	if got := ag.Used["Gemini Models 5h"]; got != 8 {
		t.Fatalf("allowance used = %v, want 8 (5 + 3; the run across a reset doesn't count)", got)
	}
	a, b := l.BySpec["specs/a.md"], l.BySpec["specs/b.md"]
	if a == nil || a.Runs != 2 || a.Used["Gemini Models 5h"] != 8 || b == nil || b.Runs != 1 || b.Used["Gemini Models 5h"] != 0 {
		t.Fatalf("by spec: a = %+v, b = %+v", a, b)
	}
	if len(l.Skipped) != 1 || !strings.Contains(l.Skipped[0], "broken.json") {
		t.Fatalf("skipped = %q", l.Skipped)
	}

	var out bytes.Buffer
	l.Print(&out)
	for _, want := range []string{"By engine", "antigravity: 3 runs, 4m30s wall time, 3600 tokens, 2 ok, 1 vetoed",
		"Gemini Models 5h: 8.0% of allowance used", "By spec", "specs/a.md: 2 runs", "skipped "} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}

	all, err := Load(dir, time.Time{})
	if err != nil || all.ByEngine["antigravity"].Runs != 4 {
		t.Fatalf("without --since, want 4 runs: %+v, %v", all.ByEngine["antigravity"], err)
	}
}

// SPEC-gumbo-ledger-dispatch SCN-001: a dispatch folder's run records are counted with the top
// level's. Covers REQ-LDP-001.
func TestLedgerReadsDispatchFolders(t *testing.T) {
	dir := t.TempDir()
	write := func(sub string, r *record.Record) {
		folder := filepath.Join(dir, sub)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(folder, r.ID+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("", run("bbbbbbbb01", "antigravity", "specs/a.md", now.Add(-time.Hour), "ok", 80, 75, reset1, reset1))
	write("0mxdispatch01", run("bbbbbbbb02", "claude-code", "specs/a.md", now.Add(-50*time.Minute), "ok", 80, 75, reset1, reset1))
	write("0mxdispatch01", run("bbbbbbbb03", "antigravity", "specs/a.md", now.Add(-40*time.Minute), "ok", 75, 70, reset1, reset1))
	// Deeper than a direct subfolder: not read.
	write(filepath.Join("0mxdispatch01", "deeper"), run("bbbbbbbb04", "antigravity", "specs/a.md", now.Add(-30*time.Minute), "ok", 70, 65, reset1, reset1))

	l, err := Load(dir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, tt := range l.ByEngine {
		total += tt.Runs
	}
	if total != 3 || l.BySpec["specs/a.md"].Runs != 3 || len(l.Skipped) != 0 {
		t.Fatalf("want 3 runs counted, got %d (by engine %+v, skipped %q)", total, l.ByEngine, l.Skipped)
	}
}
