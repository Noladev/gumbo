package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Claude Code reports its allowance only to its status line (SPEC-gumbo-ledger REQ-BUD-006,
// REQ-BUD-007). Its input carries, for subscribers and after the first response:
//
//	"rate_limits": {"five_hour": {"used_percentage": 23.5, "resets_at": 1738425600},
//	                "seven_day": {"used_percentage": 41.2, "resets_at": 1738857600}}
//
// with resets_at in Unix seconds. `gumbo statusline` saves that, and Budget reads it back.
//
// Headless runs never draw the status line, but with `--output-format stream-json` Claude Code
// reports each window as it changes (2.1.337, undocumented; the Agent SDK's SDKRateLimitEvent):
//
//	{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"seven_day",
//	 "resetsAt":1738857600,"unifiedWindows":{
//	   "seven_day":{"utilization":0.3,"resetsAt":1738857600,"status":"allowed"},
//	   "seven_day_overage_included":{"utilization":0.5,"resetsAt":1738857600,"status":"allowed"}}}}
//
// with each window's utilization a fraction and resetsAt in Unix seconds. Gumbo reads the
// five_hour and seven_day entries of unifiedWindows and ignores the rest (REQ-LDP-007). Run
// saves those into the same snapshot (SPEC-gumbo-ledger-dispatch REQ-LDP-002), keeping
// windows the run didn't report.

// claudeWindows maps Claude Code's window names to Gumbo's, in display order.
var claudeWindows = []struct{ key, name string }{{"five_hour", "5h"}, {"seven_day", "weekly"}}

const claudePool = "Claude"

type statusInput struct {
	Model *struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
	RateLimits map[string]*struct {
		UsedPercentage *float64 `json:"used_percentage"`
		ResetsAt       int64    `json:"resets_at"`
	} `json:"rate_limits"`
}

type savedWindow struct {
	Window   string    `json:"window"`
	UsedPct  float64   `json:"usedPct"`
	ResetsAt time.Time `json:"resetsAt"`
	// SeenAt is when this window was reported, when that differs from the snapshot's SeenAt
	// (a headless run saves only the windows it saw, and keeps the others).
	SeenAt time.Time `json:"seenAt,omitzero"`
}

type claudeSnapshot struct {
	SeenAt  time.Time     `json:"seenAt"`
	Windows []savedWindow `json:"windows"`
}

// Home is Gumbo's per-user folder: GUMBO_HOME, or .gumbo in the user's home.
func Home() (string, error) {
	if h := os.Getenv("GUMBO_HOME"); h != "" {
		return h, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".gumbo"), nil
}

func snapshotPath() (string, error) {
	h, err := Home()
	return filepath.Join(h, "claude-budget.json"), err
}

// StatusLine reads Claude Code's status line input, saves its rate limits when it has any,
// and returns the line to print. A save failure doesn't stop the line from printing.
func StatusLine(input []byte, now time.Time) (string, error) {
	var in statusInput
	if err := json.Unmarshal(input, &in); err != nil {
		return "Gumbo", fmt.Errorf("status line input: %w", err)
	}
	parts := []string{}
	if in.Model != nil && in.Model.DisplayName != "" {
		parts = append(parts, in.Model.DisplayName)
	}
	// Merge into the snapshot rather than replace it: an input without one of the windows
	// mustn't erase a reading of that window that a headless run saved.
	seen := map[string]savedWindow{}
	for _, w := range claudeWindows {
		rl := in.RateLimits[w.key]
		if rl == nil || rl.UsedPercentage == nil {
			continue
		}
		seen[w.name] = savedWindow{Window: w.name, UsedPct: *rl.UsedPercentage, ResetsAt: time.Unix(rl.ResetsAt, 0).UTC(), SeenAt: now.UTC()}
		parts = append(parts, fmt.Sprintf("%s %.0f%% used", w.name, *rl.UsedPercentage))
	}
	line := strings.Join(parts, " · ")
	if line == "" {
		line = "Claude Code"
	}
	return line, saveWindows(seen, now)
}

// parseRateLimitEvent reads the windows of one stream-json rate_limit_event from
// rate_limit_info.unifiedWindows (REQ-LDP-007). It returns only the five_hour and seven_day
// entries Gumbo recognises; an entry with a missing field, or a utilization that isn't a
// fraction, is skipped, and any other entry is ignored.
func parseRateLimitEvent(b []byte, seen time.Time) []savedWindow {
	var ev struct {
		Info *struct {
			Windows map[string]json.RawMessage `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	if json.Unmarshal(b, &ev) != nil || ev.Info == nil {
		return nil
	}
	var ws []savedWindow
	for _, w := range claudeWindows {
		raw, ok := ev.Info.Windows[w.key]
		if !ok {
			continue
		}
		var e struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    *float64 `json:"resetsAt"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Utilization == nil || e.ResetsAt == nil {
			continue
		}
		u, at := *e.Utilization, *e.ResetsAt
		if u < 0 || u > 1 || at <= 0 {
			continue
		}
		ws = append(ws, savedWindow{Window: w.name, UsedPct: u * 100, ResetsAt: time.Unix(int64(at), 0).UTC(), SeenAt: seen.UTC()})
	}
	return ws
}

// saveWindows writes the windows a headless run or the status line reported into the snapshot, keeping the saved
// values of windows it didn't report (REQ-LDP-006), and keeping a saved window that was seen
// after the run's report of it: a long run can finish after the status line saved a newer
// reading, and the older one would show more allowance than is left.
func saveWindows(seen map[string]savedWindow, now time.Time) error {
	if len(seen) == 0 {
		return nil
	}
	old, err := readSnapshot()
	if err != nil {
		old = nil // an unreadable snapshot has nothing worth keeping
	}
	incoming := map[string]savedWindow{}
	for name, w := range seen {
		if w.SeenAt.IsZero() {
			w.SeenAt = now.UTC()
		}
		incoming[name] = w
	}
	snap := claudeSnapshot{SeenAt: now.UTC()}
	if old != nil {
		for _, w := range old.Windows {
			if w.SeenAt.IsZero() {
				w.SeenAt = old.SeenAt
			}
			if s, ok := incoming[w.Window]; ok {
				if !w.SeenAt.After(s.SeenAt) {
					continue // the run's reading is as new or newer
				}
				delete(incoming, w.Window)
			}
			snap.Windows = append(snap.Windows, w)
		}
	}
	for _, w := range claudeWindows {
		if s, ok := incoming[w.name]; ok {
			snap.Windows = append(snap.Windows, s)
		}
	}
	order := map[string]int{}
	for i, w := range claudeWindows {
		order[w.name] = i
	}
	sort.SliceStable(snap.Windows, func(i, j int) bool { return order[snap.Windows[i].Window] < order[snap.Windows[j].Window] })
	return saveSnapshot(snap)
}

func saveSnapshot(snap claudeSnapshot) error {
	path, err := snapshotPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "claude-budget-*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// readSnapshot reads the saved snapshot: nil, nil when there is none.
func readSnapshot() (*claudeSnapshot, error) {
	path, err := snapshotPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snap claudeSnapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &snap, nil
}

// claudeBudget reads the saved snapshot: nil, nil when there is none.
func claudeBudget(now time.Time) ([]Window, error) {
	snap, err := readSnapshot()
	if snap == nil || err != nil {
		return nil, err
	}
	ws := []Window{}
	for _, s := range snap.Windows {
		if !s.ResetsAt.After(now) {
			continue // that window has reset since; its old reading means nothing now
		}
		asOf := snap.SeenAt
		if !s.SeenAt.IsZero() {
			asOf = s.SeenAt
		}
		ws = append(ws, Window{Pool: claudePool, Window: s.Window, RemainingPct: clamp(100 - s.UsedPct), ResetsAt: s.ResetsAt, AsOf: asOf})
	}
	sort.SliceStable(ws, func(i, j int) bool { return ws[i].Window < ws[j].Window })
	if len(ws) == 0 {
		return nil, nil
	}
	return ws, nil
}

func clamp(p float64) float64 {
	switch {
	case p < 0:
		return 0
	case p > 100:
		return 100
	}
	return p
}
