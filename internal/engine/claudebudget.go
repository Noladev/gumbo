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
	snap := claudeSnapshot{SeenAt: now.UTC()}
	for _, w := range claudeWindows {
		rl := in.RateLimits[w.key]
		if rl == nil || rl.UsedPercentage == nil {
			continue
		}
		snap.Windows = append(snap.Windows, savedWindow{Window: w.name, UsedPct: *rl.UsedPercentage, ResetsAt: time.Unix(rl.ResetsAt, 0).UTC()})
		parts = append(parts, fmt.Sprintf("%s %.0f%% used", w.name, *rl.UsedPercentage))
	}
	line := strings.Join(parts, " · ")
	if line == "" {
		line = "Claude Code"
	}
	if len(snap.Windows) == 0 {
		return line, nil
	}
	return line, saveSnapshot(snap)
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

// claudeBudget reads the saved snapshot: nil, nil when there is none.
func claudeBudget(now time.Time) ([]Window, error) {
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
	ws := []Window{}
	for _, s := range snap.Windows {
		if !s.ResetsAt.After(now) {
			continue // that window has reset since; its old reading means nothing now
		}
		ws = append(ws, Window{Pool: claudePool, Window: s.Window, RemainingPct: clamp(100 - s.UsedPct), ResetsAt: s.ResetsAt, AsOf: snap.SeenAt})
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
