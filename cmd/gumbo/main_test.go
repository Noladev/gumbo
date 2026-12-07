package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
)

type stub struct {
	id  string
	ws  []engine.Window
	ran bool
}

func (s *stub) ID() string                           { return s.id }
func (s *stub) Describe(context.Context) engine.Info { return engine.Info{ID: s.id} }
func (s *stub) Run(context.Context, engine.Request) (*engine.Result, error) {
	s.ran = true
	return nil, fmt.Errorf("stub doesn't run")
}
func (s *stub) Budget(context.Context) ([]engine.Window, error) { return s.ws, nil }

func low() []engine.Window {
	return []engine.Window{{Pool: "Gemini Models", Window: "5h", RemainingPct: 5, ResetsAt: time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)}}
}

// SPEC-gumbo-ledger SCN-001. Covers REQ-BUD-001, REQ-BUD-002.
func TestPrintBudget(t *testing.T) {
	engs := map[string]engine.Engine{
		"claude-code": &stub{id: "claude-code"},
		"antigravity": &stub{id: "antigravity", ws: []engine.Window{{Pool: "Gemini Models", Window: "5h", RemainingPct: 40, ResetsAt: time.Now().Add(time.Hour)}}},
	}
	var out bytes.Buffer
	printBudget(&out, []string{"claude-code", "antigravity"}, func(id string) (engine.Engine, error) { return engs[id], nil })
	for _, want := range []string{"claude-code  unknown", "antigravity  Gemini Models", "5h", "40.0% left, resets "} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
}

// SPEC-gumbo-ledger SCN-002. Covers REQ-BUD-004.
func TestLagniappeGuardExitsTwo(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(spec, []byte("a spec"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &stub{id: "antigravity", ws: low()}
	getEngine = func(string) (engine.Engine, error) { return s, nil }
	t.Cleanup(func() { getEngine = engine.Get })

	var out bytes.Buffer
	code, err := runLagniappe([]string{"--engine", "antigravity", "--spec", spec, "--min-remaining", "10", "--runs", filepath.Join(dir, "runs")}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || s.ran || !strings.Contains(out.String(), "NOT STARTED: Gemini Models 5h window has 5% left") {
		t.Fatalf("code %d, ran %v, output:\n%s", code, s.ran, out.String())
	}
	if _, err := runLagniappe([]string{"--engine", "x", "--spec", spec, "--min-remaining", "150"}, &out); err == nil {
		t.Fatal("--min-remaining 150 was accepted")
	}
}
