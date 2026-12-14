package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// SPEC-gumbo-readme-micro: the README after its opening, its command reference and its wording.

// readmeMicroSections are the README's sections after its opening, in order.
var readmeMicroSections = []string{
	"Why a micro-factory",
	"What works today",
	"What runs on your machine",
	"Within the terms",
	"Try it",
	"Commands",
	"Built from parts you can use alone",
	"License",
}

// specReadmeText returns the two blocks under the spec's "README text" heading: the status
// note and everything after it.
func specReadmeText(spec string) (status, rest string, err error) {
	spec = strings.ReplaceAll(spec, "\r\n", "\n")
	i := strings.Index(spec, "\n## README text\n")
	if i < 0 {
		return "", "", fmt.Errorf("the spec has no README text section")
	}
	m := regexp.MustCompile("(?s)````markdown\n(.*?)````\n").FindAllStringSubmatch(spec[i:], -1)
	if len(m) != 2 {
		return "", "", fmt.Errorf("the spec's README text holds %d blocks, want 2", len(m))
	}
	return m[0][1], m[1][1], nil
}

// isCommandRow reports whether l is a body row of the Commands table.
func isCommandRow(l string) bool {
	return strings.HasPrefix(strings.TrimSpace(l), "| `gumbo")
}

// withoutCommandRows drops the Commands table's body rows, which REQ-RMF-003 governs.
func withoutCommandRows(text string) string {
	var keep []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if !isCommandRow(l) {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// readmeTail returns the README from its status note on, or an error if there is none.
func readmeTail(readme string) (string, error) {
	readme = strings.ReplaceAll(readme, "\r\n", "\n")
	i := strings.Index(readme, "> **Status:")
	if i < 0 {
		return "", fmt.Errorf("the README has no status note")
	}
	return readme[i:], nil
}

// checkReadmeText reports how the README, from its status note on, differs from the spec's text,
// leaving out the Commands table's rows.
func checkReadmeText(readme, status, rest string) error {
	tail, err := readmeTail(readme)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(tail, status) {
		return fmt.Errorf("the status note isn't the spec's:\n%s", tail[:min(len(tail), len(status))])
	}
	got := strings.TrimSpace(withoutCommandRows(tail[len(status):]))
	want := strings.TrimSpace(withoutCommandRows(rest))
	if got == want {
		return nil
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) && i < len(w); i++ {
		if g[i] != w[i] {
			return fmt.Errorf("line %d after the status note is %q, want %q", i+1, g[i], w[i])
		}
	}
	return fmt.Errorf("the README after its status note has %d lines, want %d", len(g), len(w))
}

// sectionTitles returns the README's "## " headings in order.
func sectionTitles(readme string) []string {
	var titles []string
	for _, l := range strings.Split(strings.ReplaceAll(readme, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(l, "## ") {
			titles = append(titles, strings.TrimSpace(strings.TrimPrefix(l, "## ")))
		}
	}
	return titles
}

// SPEC-gumbo-readme-micro SCN-001. Covers REQ-RMF-001, REQ-RMF-002.
func TestReadmeMicroText(t *testing.T) {
	readme := readREADME(t)
	status, rest, err := specReadmeText(readRepoFile(t, "specs/gumbo-readme-micro.md"))
	if err != nil {
		t.Fatal(err)
	}

	// covers REQ-RMF-001
	if !strings.Contains(status, "[factory runs](docs/RUNS.md)") {
		t.Error("the spec's status note doesn't link to docs/RUNS.md")
	}
	tail, err := readmeTail(readme)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tail, status) {
		t.Errorf("the README's status note isn't the spec's")
	}
	light := strings.Index(readme, "Gumbo is a light factory, not a dark one.")
	if light < 0 || light > strings.Index(readme, "> **Status:") {
		t.Error("the status note doesn't follow the light-factory paragraph")
	}

	// covers REQ-RMF-002
	if got, want := strings.Join(sectionTitles(readme), " / "), strings.Join(readmeMicroSections, " / "); got != want {
		t.Errorf("sections are %q, want %q", got, want)
	}
	if err := checkReadmeText(readme, status, rest); err != nil {
		t.Error(err)
	}
	// A changed sentence, or a missing section, must fail.
	changed := strings.Replace(readme, "One Go binary, no dependencies.", "One Go binary.", 1)
	if checkReadmeText(changed, status, rest) == nil {
		t.Error("a changed sentence was accepted")
	}
	cut := readme[:strings.Index(readme, "## Within the terms")] + readme[strings.Index(readme, "## Try it"):]
	if checkReadmeText(cut, status, rest) == nil {
		t.Error("a README without Within the terms was accepted")
	}
	// The Commands rows aren't held to the spec's text: a new command's row doesn't fail it.
	extra := strings.Replace(readme, "| `gumbo version` |", "| `gumbo new` | New |\n| `gumbo version` |", 1)
	if err := checkReadmeText(extra, status, rest); err != nil {
		t.Errorf("an added Commands row failed the text check: %v", err)
	}
}

// usageCommands returns the commands gumbo's usage lists, each with its subcommand where usage
// names one (`gumbo record validate`).
func usageCommands(usageText string) []string {
	var cmds []string
	for _, l := range strings.Split(usageText, "\n") {
		if !strings.HasPrefix(l, "  gumbo ") {
			continue
		}
		// The synopsis ends where a run of spaces starts the description.
		synopsis := regexp.MustCompile(`\s{2,}`).Split(strings.TrimSpace(l), 2)[0]
		words := strings.Fields(synopsis)
		name := []string{"gumbo"}
		for _, w := range words[1:] {
			if !regexp.MustCompile(`^[a-z][a-z-]*$`).MatchString(w) {
				break
			}
			name = append(name, w)
		}
		cmds = append(cmds, strings.Join(name, " "))
	}
	return cmds
}

// commandsTable returns the commands named in the README's Commands table, one per row.
func commandsTable(readme string) ([]string, error) {
	lines := strings.Split(strings.ReplaceAll(readme, "\r\n", "\n"), "\n")
	in := false
	var table []string
	for _, l := range lines {
		if strings.HasPrefix(l, "## ") {
			if in {
				break
			}
			in = strings.TrimSpace(l) == "## Commands"
			continue
		}
		if in && strings.HasPrefix(strings.TrimSpace(l), "|") {
			table = append(table, strings.TrimSpace(l))
		}
	}
	if len(table) < 3 {
		return nil, fmt.Errorf("no Commands section with a table")
	}
	if !strings.HasPrefix(table[0], "| Command | What it does |") {
		return nil, fmt.Errorf("Commands table header is %q", table[0])
	}
	var cmds []string
	for _, l := range table[2:] {
		cell := strings.TrimSpace(strings.Split(strings.Trim(l, "|"), "|")[0])
		m := regexp.MustCompile("^`(gumbo[^`]*)`$").FindStringSubmatch(cell)
		if m == nil {
			return nil, fmt.Errorf("row %q doesn't name a gumbo command", l)
		}
		cmds = append(cmds, m[1])
	}
	return cmds, nil
}

// diffCommands reports the commands usage lists without a row, and the rows usage doesn't list.
func diffCommands(table, listed []string) []string {
	count := map[string]int{}
	for _, c := range listed {
		count[c]++
	}
	for _, c := range table {
		count[c]--
	}
	var problems []string
	for c, n := range count {
		switch {
		case n > 0:
			problems = append(problems, fmt.Sprintf("gumbo lists %q, but the Commands table has no row for it", c))
		case n < 0:
			problems = append(problems, fmt.Sprintf("the Commands table has a row for %q, which gumbo doesn't list", c))
		}
	}
	sort.Strings(problems)
	return problems
}

// SPEC-gumbo-readme-micro SCN-002. Covers REQ-RMF-003, REQ-RMF-004.
func TestReadmeCommandsMatchUsage(t *testing.T) {
	listed := usageCommands(usage)
	if strings.Join(listed, ",") == "" || !strings.Contains(strings.Join(listed, ","), "gumbo record validate") {
		t.Fatalf("usage commands parsed as %q", listed)
	}
	table, err := commandsTable(readREADME(t))
	if err != nil {
		t.Fatal(err)
	}
	// covers REQ-RMF-003
	for _, p := range diffCommands(table, listed) {
		t.Error(p)
	}
	// covers REQ-RMF-004: a command without a row, or a row for no command, must fail.
	if p := diffCommands(table, append(append([]string{}, listed...), "gumbo new")); len(p) != 1 || !strings.Contains(p[0], "gumbo new") {
		t.Errorf("a command without a row gave %q, want one problem naming it", p)
	}
	if p := diffCommands(append(append([]string{}, table...), "gumbo gone"), listed); len(p) != 1 || !strings.Contains(p[0], "gumbo gone") {
		t.Errorf("a row for no command gave %q, want one problem naming it", p)
	}
	if p := diffCommands(append(append([]string{}, table...), table[0]), listed); len(p) != 1 {
		t.Errorf("a duplicated row gave %q, want one problem", p)
	}
}

// factoryWord matches "factory" and "factories" in any letter case.
var factoryWord = regexp.MustCompile(`(?i)factor(y|ies)`)

// allowedFactory are the phrases REQ-RMF-005 allows "factory" and "factories" within.
var allowedFactory = regexp.MustCompile(`(?i)micro-factory|software factories|software factory|light factory|factory runs`)

// strayFactories returns each use of "factory" or "factories" in text outside the allowed
// phrases, with a little context.
func strayFactories(text string) []string {
	text = strings.Join(strings.Fields(text), " ")
	text = allowedFactory.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat("_", len(s)) })
	var stray []string
	for _, loc := range factoryWord.FindAllStringIndex(text, -1) {
		stray = append(stray, text[max(0, loc[0]-30):min(len(text), loc[1]+10)])
	}
	return stray
}

// SPEC-gumbo-readme-micro SCN-001. Covers REQ-RMF-005, REQ-RMF-006.
func TestReadmeFactoryWording(t *testing.T) {
	// covers REQ-RMF-005
	for _, s := range strayFactories(readREADME(t)) {
		t.Errorf("README uses factory outside the allowed phrases: %q", s)
	}
	// covers REQ-RMF-006
	for _, bad := range []string{
		"Gumbo is a factory.",
		"Gumbo is a\nFactory for teams.",
		"Dark factories are not for us.",
		"the FACTORY floor",
	} {
		if len(strayFactories(bad)) == 0 {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, ok := range []string{
		"Gumbo is a micro-factory.",
		"Software factories route work; a software\nfactory costs money.",
		"a light factory, not a dark one",
		"[factory runs](docs/RUNS.md)",
	} {
		if s := strayFactories(ok); len(s) != 0 {
			t.Errorf("%q was rejected: %q", ok, s)
		}
	}
}

// SPEC-gumbo-readme-micro SCN-003. Covers REQ-RMF-007, REQ-RMF-009.
// gumbo run with no arguments prints usage, so usage's first line is the first line it prints.
func TestUsageFirstLineSaysMicroFactory(t *testing.T) {
	first, _, _ := strings.Cut(usage, "\n")
	if want := "gumbo: a governed software micro-factory for solo builders and small teams, on your subscriptions."; first != want {
		t.Errorf("gumbo's first usage line is %q, want %q", first, want)
	}
}

// SPEC-gumbo-readme-micro SCN-003. Covers REQ-RMF-008, REQ-RMF-009.
func TestCapabilitiesTitleSaysMicroFactory(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "CAPABILITIES.md"))
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if want := "# What a software factory is expected to do, and what a micro-factory like Gumbo does on subscriptions"; first != want {
		t.Errorf("docs/CAPABILITIES.md's title is %q, want %q", first, want)
	}
}
