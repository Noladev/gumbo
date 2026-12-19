package main

import (
	"encoding/json"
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
	// The micro-factory text (SPEC-gumbo-readme-micro) words the guard as the owner approved it.
	want := "It won't start a run when an allowance window has less left than you set"
	if !strings.Contains(text, want) {
		t.Errorf("README doesn't describe the quota guard: want %q", want)
	}
	if !strings.Contains(text, "don't start a run when an allowance window is nearly spent | works | `--min-remaining`") {
		t.Error("README doesn't name --min-remaining where it lists the guard")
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

func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tagline returns the README's first bold line, its whitespace collapsed.
func tagline(readme string) (string, error) {
	m := regexp.MustCompile(`(?s)\*\*(.+?)\*\*`).FindStringSubmatch(readme)
	if m == nil {
		return "", fmt.Errorf("README has no bold line")
	}
	return strings.Join(strings.Fields(m[1]), " "), nil
}

// pluginDescription returns the description the README's tagline asks of the plugin manifest.
func pluginDescription(tag string) string {
	if tag == "" {
		return "Gumbo: "
	}
	r := []rune(tag)
	return "Gumbo: " + strings.ToLower(string(r[0])) + string(r[1:])
}

// checkPluginDescription reports how the manifest's description differs from the tagline.
func checkPluginDescription(readme string, manifest []byte) error {
	tag, err := tagline(readme)
	if err != nil {
		return err
	}
	var m struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return fmt.Errorf("plugin manifest: %v", err)
	}
	if want := pluginDescription(tag); m.Description != want {
		return fmt.Errorf("plugin description %q, want %q", m.Description, want)
	}
	return nil
}

// SPEC-gumbo-positioning SCN-001. Covers REQ-POS-001, REQ-POS-002, REQ-POS-003.
func TestReadmeOpening(t *testing.T) {
	readme := readREADME(t)
	tag, err := tagline(readme)
	if err != nil {
		t.Fatal(err)
	}
	// covers REQ-POS-001
	if want := "A governed software micro-factory for solo builders and small teams (1–10), built on the coding-agent subscriptions you already pay for."; tag != want {
		t.Errorf("tagline %q, want %q", tag, want)
	}
	var paras []string
	for _, p := range strings.Split(strings.ReplaceAll(readme, "\r\n", "\n"), "\n\n") {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" || strings.HasPrefix(p, "#") || strings.HasPrefix(p, "**") {
			continue
		}
		paras = append(paras, p)
	}
	if len(paras) < 2 {
		t.Fatalf("README has %d opening paragraphs, want at least 2", len(paras))
	}
	// covers REQ-POS-002
	if q := "what does a right-sized micro-factory look like for one builder or a team of up to ten, running on the subscriptions they already have?"; !strings.Contains(paras[0], q) {
		t.Errorf("first paragraph doesn't ask %q:\n%s", q, paras[0])
	}
	if strings.Contains(paras[0], "two to ten") {
		t.Error("first paragraph still asks about a team of two to ten")
	}
	// covers REQ-POS-003
	light := "Gumbo is a light factory, not a dark one. People stay at the two gates that matter: approving the work and merging the result. Between them, Gumbo automates a bounded build, locked checks and a review by a different model family, within the plan allowances you already pay for."
	if paras[1] != light {
		t.Errorf("second paragraph %q, want %q", paras[1], light)
	}
}

// SPEC-gumbo-positioning SCN-002. Covers REQ-POS-004, REQ-POS-005.
func TestPluginDescriptionMatchesTagline(t *testing.T) {
	readme := readREADME(t)
	manifest := []byte(readRepoFile(t, "plugin/plugin.json"))
	if err := checkPluginDescription(readme, manifest); err != nil {
		t.Error(err)
	}
	// A changed tagline without a changed description must fail.
	changed := strings.Replace(readme, "**A governed", "**A different", 1)
	if err := checkPluginDescription(changed, manifest); err == nil {
		t.Error("a changed tagline with an unchanged description was accepted")
	}
}

// SPEC-gumbo-positioning SCN-002. Covers REQ-POS-006.
func TestCapabilitiesDropsProductionGrade(t *testing.T) {
	text := strings.ToLower(strings.Join(strings.Fields(readRepoFile(t, "docs/CAPABILITIES.md")), " "))
	if strings.Contains(text, "production-grade") {
		t.Error("docs/CAPABILITIES.md contains \"production-grade\"")
	}
}

// readmeSection returns the body of the README section titled title, with whitespace collapsed.
func readmeSection(readme, title string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(readme, "\r\n", "\n"), "\n")
	var body []string
	in := false
	for _, l := range lines {
		if strings.HasPrefix(l, "## ") {
			if in {
				break
			}
			in = strings.TrimSpace(l) == "## "+title
			continue
		}
		if in {
			body = append(body, l)
		}
	}
	return strings.Join(strings.Fields(strings.Join(body, " ")), " "), in
}

// SPEC-gumbo-positioning SCN-003. Covers REQ-POS-007, REQ-POS-008, REQ-POS-009.
func TestReadmeWhatRunsOnYourMachine(t *testing.T) {
	sec, ok := readmeSection(readREADME(t), "What runs on your machine")
	if !ok {
		t.Fatal("README has no section titled \"What runs on your machine\"")
	}
	for _, c := range []struct{ req, phrase string }{
		// covers REQ-POS-007
		// worded as SPEC-gumbo-readme-micro's owner-approved text has it
		{"REQ-POS-007", "The author and the checks run as your own operating-system account, and the checks run code the author wrote."},
		{"REQ-POS-007", "a file named by its full path can still be read, a program can still ask your operating system's credential store directly, and the network is open."},
		// covers REQ-POS-008
		{"REQ-POS-008", "Only approved work starts a run."},
		// worded as SPEC-gumbo-author-checks REQ-ACK-005 has it
		{"REQ-POS-008", "The author can run only Gumbo's check runner."},
		{"REQ-POS-008", "AI API keys are removed** from the author's and the checks' environment."},
		{"REQ-POS-008", "The judge can't change files."},
		// covers REQ-POS-009
		// worded as SPEC-gumbo-author-checks REQ-ACK-006 has it
		{"REQ-POS-009", "Sandboxing is planned: see"},
		{"REQ-POS-009", "](docs/ROADMAP.md)"},
	} {
		if !strings.Contains(sec, c.phrase) {
			t.Errorf("%s: section doesn't say %q", c.req, c.phrase)
		}
	}
}

// checksHomeBullet is the bullet on the checks' home folder, as REQ-CEG-003 gives it, ending at
// "and the network is open." as SPEC-gumbo-author-checks REQ-ACK-006 has it.
const checksHomeBullet = "- **The checks Gumbo runs get a home folder of their own** and no credential variables, and git in a check has its general credential helper switched off, so code the author wrote doesn't find your SSH keys, GitHub login or cloud credentials where tools look for them. This isn't a sandbox: a file named by its full path can still be read, a program can still ask your operating system's credential store directly, and the network is open. - **The judge can't change files.**"

// SPEC-gumbo-check-env-git SCN-003. Covers REQ-CEG-003.
func TestReadmeChecksHomeBullet(t *testing.T) {
	sec, ok := readmeSection(readREADME(t), "What runs on your machine")
	if !ok {
		t.Fatal("README has no section titled \"What runs on your machine\"")
	}
	if !strings.Contains(sec, checksHomeBullet) {
		t.Errorf("the README's checks bullet isn't REQ-CEG-003's:\n%s", sec)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "specs", "gumbo-readme-micro.md"))
	if err != nil {
		t.Fatal(err)
	}
	if spec := strings.Join(strings.Fields(string(b)), " "); !strings.Contains(spec, checksHomeBullet) {
		t.Error("SPEC-gumbo-readme-micro's checks bullet isn't REQ-CEG-003's")
	}
}

// authorRunsBullet is the bullet on what the author may run, as REQ-ACK-005 gives it.
const authorRunsBullet = "- **The author can run only Gumbo's check runner.** Its tools are limited to editing files and running `gumbo checks --run`, which runs the locked checks the way Gumbo does and refuses if the check list changed. - **AI API keys are removed**"

// sandboxPlanned is the paragraph after the bullets, as REQ-ACK-006 gives it.
const sandboxPlanned = "- **The judge can't change files.** It reads the spec and the diff, and only answers. Sandboxing is planned: see [docs/ROADMAP.md](docs/ROADMAP.md)."

// SPEC-gumbo-author-checks SCN-004. Covers REQ-ACK-005, REQ-ACK-006.
func TestReadmeAuthorRunsOnlyChecks(t *testing.T) {
	sec, ok := readmeSection(readREADME(t), "What runs on your machine")
	if !ok {
		t.Fatal("README has no section titled \"What runs on your machine\"")
	}
	spec := strings.Join(strings.Fields(readRepoFile(t, "specs/gumbo-readme-micro.md")), " ")
	for _, c := range []struct{ req, text string }{
		// covers REQ-ACK-005
		{"REQ-ACK-005", authorRunsBullet},
		// covers REQ-ACK-006
		{"REQ-ACK-006", "and the network is open. - **The judge can't change files.**"},
		{"REQ-ACK-006", sandboxPlanned},
	} {
		if !strings.Contains(sec, c.text) {
			t.Errorf("%s: the README doesn't say %q", c.req, c.text)
		}
		if !strings.Contains(spec, c.text) {
			t.Errorf("%s: SPEC-gumbo-readme-micro doesn't say %q", c.req, c.text)
		}
	}
	// covers REQ-ACK-005, REQ-ACK-006: the old wording is gone from both.
	for _, old := range []string{
		"The author can't run commands other than the locked checks.",
		"The author's own runs of the checks, during its turn, still use your environment.",
		"Sending the author's runs of the checks through the same environment",
	} {
		if strings.Contains(sec, old) {
			t.Errorf("the README still says %q", old)
		}
		if strings.Contains(spec, old) {
			t.Errorf("SPEC-gumbo-readme-micro still says %q", old)
		}
	}
}
