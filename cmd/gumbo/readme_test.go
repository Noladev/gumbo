package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// claimRow is one row of the README's "What works today" table.
type claimRow struct {
	control, status, command string
}

var backticked = regexp.MustCompile("`([^`]+)`")

// worksTable finds the "What works today" section of readme and returns its table rows,
// or an error if the section, the table or its columns aren't as the spec asks.
func worksTable(readme string) ([]claimRow, error) {
	lines := strings.Split(strings.ReplaceAll(readme, "\r\n", "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "## What works today" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("no section titled %q", "What works today")
	}
	var table []string
	for _, l := range lines[start:] {
		if strings.HasPrefix(l, "## ") {
			break
		}
		if strings.HasPrefix(strings.TrimSpace(l), "|") {
			table = append(table, strings.TrimSpace(l))
		} else if len(table) > 0 {
			break
		}
	}
	if len(table) < 3 {
		return nil, fmt.Errorf("the section holds no table with rows")
	}
	cells := func(l string) []string {
		parts := strings.Split(strings.Trim(l, "|"), "|")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts
	}
	if h := cells(table[0]); strings.Join(h, ",") != "Control,Status,Command" {
		return nil, fmt.Errorf("table columns are %q, want Control, Status, Command", h)
	}
	var rows []claimRow
	for _, l := range table[2:] {
		c := cells(l)
		if len(c) != 3 {
			return nil, fmt.Errorf("row %q has %d cells, want 3", l, len(c))
		}
		rows = append(rows, claimRow{c[0], c[1], c[2]})
	}
	return rows, nil
}

// checkClaims returns a problem for every row that breaks the table's rules, given the text
// gumbo prints when run with no arguments.
func checkClaims(rows []claimRow, usageText string) []string {
	var problems []string
	for _, r := range rows {
		switch r.status {
		case "planned":
			if r.command != "-" {
				problems = append(problems, fmt.Sprintf("planned row %q has command %q, want -", r.control, r.command))
			}
		case "works":
			names := backticked.FindAllStringSubmatch(r.command, -1)
			if len(names) == 0 {
				problems = append(problems, fmt.Sprintf("works row %q names no command or flag in backticks", r.control))
			}
			for _, n := range names {
				name := n[1]
				if !strings.HasPrefix(name, "gumbo") && !strings.HasPrefix(name, "-") {
					problems = append(problems, fmt.Sprintf("works row %q names %q, not a gumbo command or flag", r.control, name))
				} else if !strings.Contains(usageText, name) {
					problems = append(problems, fmt.Sprintf("works row %q names %q, which gumbo's usage doesn't list", r.control, name))
				}
			}
		default:
			problems = append(problems, fmt.Sprintf("row %q has status %q, want works or planned", r.control, r.status))
		}
	}
	return problems
}

func readREADME(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// SPEC-gumbo-docs-claims SCN-001. Covers REQ-DOC-001, REQ-DOC-002, REQ-DOC-003.
// gumbo run with no arguments prints usage, so every works row must name something in it.
func TestReadmeClaimsMatchCommands(t *testing.T) {
	rows, err := worksTable(readREADME(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range checkClaims(rows, usage) {
		t.Error(p)
	}

	// A claim for a command gumbo doesn't have must fail.
	bad := append(append([]claimRow{}, rows...), claimRow{"Made up", "works", "`gumbo nosuchcommand`"})
	if p := checkClaims(bad, usage); len(p) != 1 || !strings.Contains(p[0], "nosuchcommand") {
		t.Errorf("a works row for gumbo nosuchcommand gave problems %q, want one naming it", p)
	}
	for _, r := range []claimRow{
		{"No command", "works", "-"},
		{"Not gumbo", "works", "`make build`"},
		{"Planned with command", "planned", "`gumbo ledger`"},
		{"Odd status", "soon", "-"},
	} {
		if p := checkClaims([]claimRow{r}, usage); len(p) != 1 {
			t.Errorf("row %+v gave problems %q, want one", r, p)
		}
	}
	if _, err := worksTable("# x\n\n## What works today\n\n| Control | State | Command |\n|---|---|---|\n| a | works | `gumbo ledger` |\n"); err == nil {
		t.Error("a table with the wrong columns was accepted")
	}
	if _, err := worksTable("# x\n\n## Something else\n"); err == nil {
		t.Error("a README without the section was accepted")
	}
}

// SPEC-gumbo-docs-claims SCN-002. Covers REQ-DOC-004, REQ-DOC-005.
func TestReadmePlannedControls(t *testing.T) {
	rows, err := worksTable(readREADME(t))
	if err != nil {
		t.Fatal(err)
	}
	find := func(word string) *claimRow {
		for i := range rows {
			if strings.Contains(strings.ToLower(rows[i].control), word) {
				return &rows[i]
			}
		}
		return nil
	}
	for _, word := range []string{"holdout", "risk tier", "secret"} {
		r := find(word)
		if r == nil {
			t.Errorf("no row for %q", word)
		} else if r.status != "planned" {
			t.Errorf("row %q is %q, want planned", r.control, r.status)
		}
	}
	r := find("quota awareness")
	if r == nil {
		t.Fatal("no row for quota awareness")
	}
	if r.status != "works" || r.command != "`--min-remaining`" {
		t.Errorf("quota row is %q with %q, want works with `--min-remaining`", r.status, r.command)
	}
}

// SPEC-gumbo-docs-claims SCN-002. Covers REQ-DOC-006.
func TestReadmeDescribesQuotaGuard(t *testing.T) {
	text := strings.Join(strings.Fields(readREADME(t)), " ")
	want := "won't start a run when a reported allowance window has less than that percentage left"
	if !strings.Contains(text, want) {
		t.Errorf("README doesn't describe the quota guard: want %q", want)
	}
	if !strings.Contains(text, "`--min-remaining PCT`") {
		t.Error("README doesn't name --min-remaining PCT where it describes the guard")
	}
}

// SPEC-gumbo-docs-claims SCN-002. Covers REQ-DOC-007, REQ-DOC-008.
func TestReadmeDropsOverclaims(t *testing.T) {
	text := strings.ToLower(strings.Join(strings.Fields(readREADME(t)), " "))
	for _, phrase := range []string{"production-grade", "backs off"} {
		if strings.Contains(text, phrase) {
			t.Errorf("README contains %q", phrase)
		}
	}
}
