package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// factoryMetrics are the five metrics docs/CAPABILITIES.md names for the factory.
var factoryMetrics = []string{
	"Time to signal",
	"Judge veto rate",
	"Holdout escape rate",
	"14-day rework",
	"Cost per durable outcome",
}

// metricsSection returns the text of the "Factory metrics" section of docs/CAPABILITIES.md.
func metricsSection(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "CAPABILITIES.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	i := strings.Index(text, "\n### Factory metrics\n")
	if i < 0 {
		t.Fatal("docs/CAPABILITIES.md has no section titled Factory metrics")
	}
	section := text[i+1:]
	if j := strings.Index(section, "\n## "); j >= 0 {
		section = section[:j]
	}
	return section
}

// SPEC-gumbo-docs-claims SCN-003. Covers REQ-DOC-009.
func TestCapabilitiesMetricsAreGumbosChoice(t *testing.T) {
	text := strings.Join(strings.Fields(metricsSection(t)), " ")
	for _, want := range []string{"metrics Gumbo chose", "not an industry standard"} {
		if !strings.Contains(text, want) {
			t.Errorf("Factory metrics section doesn't say %q", want)
		}
	}
}

// SPEC-gumbo-docs-claims SCN-003. Covers REQ-DOC-010.
// Every metric has a row saying whether gumbo ledger reports it today.
func TestCapabilitiesSaysWhatLedgerReports(t *testing.T) {
	section := metricsSection(t)
	if !strings.Contains(section, "| Metric | Reported by `gumbo ledger` today |") {
		t.Fatal("Factory metrics section has no table of what `gumbo ledger` reports today")
	}
	rows := map[string]string{}
	for _, l := range strings.Split(section, "\n") {
		parts := strings.Split(strings.Trim(strings.TrimSpace(l), "|"), "|")
		if len(parts) == 2 {
			rows[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	for _, m := range factoryMetrics {
		answer, ok := rows[m]
		if !ok {
			t.Errorf("no row for metric %q", m)
			continue
		}
		if !strings.HasPrefix(answer, "Yes") && !strings.HasPrefix(answer, "No") && !strings.HasPrefix(answer, "Partly") {
			t.Errorf("metric %q says %q, want Yes, No or Partly", m, answer)
		}
	}
}
