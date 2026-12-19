// Package ledger totals what agent runs cost in subscription allowance, wall time and tokens,
// from the run records Gumbo writes (specs/gumbo-ledger.md).
package ledger

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/record"
)

// Totals is what a group of runs cost.
type Totals struct {
	Runs     int
	Seconds  float64
	Tokens   int
	Statuses map[string]int
	Used     map[string]float64 // allowance percentage used, keyed "pool window"
}

func newTotals() *Totals {
	return &Totals{Statuses: map[string]int{}, Used: map[string]float64{}}
}

// Ledger is the summary of a runs directory.
type Ledger struct {
	ByEngine map[string]*Totals
	BySpec   map[string]*Totals
	Skipped  []string // files that aren't valid run records (REQ-LED-006)
}

// Load reads every .json file in dir and in dir's direct subfolders, where a dispatch keeps its
// run records, and totals the runs that started at or after since (zero means all runs).
// Invalid files are skipped and named, not fatal (REQ-LED-001, REQ-LED-005, REQ-LED-006,
// REQ-LDP-001).
func Load(dir string, since time.Time) (*Ledger, error) {
	l := &Ledger{ByEngine: map[string]*Totals{}, BySpec: map[string]*Totals{}}
	var files []string
	for _, pattern := range []string{"*.json", filepath.Join("*", "*.json")} {
		found, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, err
		}
		for _, f := range found {
			if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() {
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		r, err := record.Parse(data)
		if err != nil {
			l.Skipped = append(l.Skipped, fmt.Sprintf("%s (%v)", filepath.ToSlash(f), err))
			continue
		}
		if !since.IsZero() && r.StartedAt.Before(since) {
			continue
		}
		l.add(r)
	}
	return l, nil
}

func (l *Ledger) add(r *record.Record) {
	used := Used(r)
	groups := []*Totals{group(l.ByEngine, r.Engine.ID)}
	if r.Subject != nil && r.Subject.Spec != "" {
		groups = append(groups, group(l.BySpec, r.Subject.Spec))
	}
	for _, t := range groups {
		t.Runs++
		t.Statuses[r.Result.Status]++
		if r.Usage != nil {
			t.Seconds += r.Usage.DurationSeconds
			t.Tokens += r.Usage.InputTokens + r.Usage.OutputTokens
		}
		for k, v := range used {
			t.Used[k] += v
		}
	}
}

func group(m map[string]*Totals, key string) *Totals {
	if m[key] == nil {
		m[key] = newTotals()
	}
	return m[key]
}

// Used is the allowance one run used, per "pool window": before minus after, counted only where
// both snapshots report a percentage and the same reset time, so a window that reset during the
// run isn't misread (REQ-LED-004). A window that refilled counts as 0, never negative.
func Used(r *record.Record) map[string]float64 {
	out := map[string]float64{}
	if r.Budget == nil {
		return out
	}
	after := map[string]record.BudgetEntry{}
	for _, e := range r.Budget.After {
		after[e.Pool+" "+e.Window] = e
	}
	for _, b := range r.Budget.Before {
		key := b.Pool + " " + b.Window
		a, ok := after[key]
		if !ok || b.RemainingPct == nil || a.RemainingPct == nil || !sameTime(b.ResetsAt, a.ResetsAt) {
			continue
		}
		d := *b.RemainingPct - *a.RemainingPct
		if d < 0 {
			d = 0
		}
		out[key] = d
	}
	return out
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// Print writes the ledger as plain text (REQ-LED-002, REQ-LED-003, REQ-LED-004).
func (l *Ledger) Print(w io.Writer) {
	section := func(title string, m map[string]*Totals) {
		fmt.Fprintf(w, "%s\n", title)
		if len(m) == 0 {
			fmt.Fprintln(w, "  (no runs)")
			return
		}
		for _, k := range sortedKeys(m) {
			t := m[k]
			fmt.Fprintf(w, "  %s: %d runs, %s, %d tokens, %s\n", k, t.Runs, wall(t.Seconds), t.Tokens, statuses(t.Statuses))
			for _, u := range sortedKeys(t.Used) {
				fmt.Fprintf(w, "    %s: %.1f%% of allowance used\n", u, t.Used[u])
			}
		}
	}
	section("By engine", l.ByEngine)
	section("By spec", l.BySpec)
	for _, s := range l.Skipped {
		fmt.Fprintf(w, "skipped %s\n", s)
	}
}

func wall(sec float64) string {
	return (time.Duration(sec * float64(time.Second))).Round(time.Second).String() + " wall time"
}

func statuses(m map[string]int) string {
	var parts []string
	for _, k := range sortedKeys(m) {
		parts = append(parts, fmt.Sprintf("%d %s", m[k], k))
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
