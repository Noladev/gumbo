package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// SPEC-gumbo-terms-page: docs/TERMS.md, its link from the README, and the roadmap.

// termsPageBlocks returns the blocks under the spec's "Page text" heading, line endings normalized.
func termsPageBlocks(spec string) ([]string, error) {
	spec = strings.ReplaceAll(spec, "\r\n", "\n")
	i := strings.Index(spec, "\n## Page text\n")
	if i < 0 {
		return nil, fmt.Errorf("the spec has no Page text section")
	}
	// The page's own "## " headings sit inside its block, so take the first two blocks after the
	// heading rather than cutting the section at the next heading.
	var blocks []string
	for _, m := range regexp.MustCompile("(?s)````markdown\n(.*?)````\n").FindAllStringSubmatch(spec[i:], 2) {
		blocks = append(blocks, m[1])
	}
	if len(blocks) != 2 {
		return nil, fmt.Errorf("the spec's Page text holds %d blocks, want 2", len(blocks))
	}
	return blocks, nil
}

// diffTermsPage reports the first line where page differs from want, with line endings
// normalized, or nil if they are the same.
func diffTermsPage(page, want string) error {
	page = strings.ReplaceAll(page, "\r\n", "\n")
	want = strings.ReplaceAll(want, "\r\n", "\n")
	if page == want {
		return nil
	}
	g, w := strings.Split(page, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) && i < len(w); i++ {
		if g[i] != w[i] {
			return fmt.Errorf("docs/TERMS.md line %d is %q, want %q", i+1, g[i], w[i])
		}
	}
	if len(g) < len(w) {
		return fmt.Errorf("docs/TERMS.md line %d is missing, want %q", len(g)+1, w[len(g)])
	}
	return fmt.Errorf("docs/TERMS.md line %d is %q, want no more lines", len(w)+1, g[len(w)])
}

// SPEC-gumbo-terms-page SCN-001. Covers REQ-TRM-001, REQ-TRM-003.
func TestTermsPageIsTheSpecText(t *testing.T) {
	blocks, err := termsPageBlocks(readRepoFile(t, "specs/gumbo-terms-page.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := readRepoFile(t, "docs/TERMS.md")

	// covers REQ-TRM-001
	if err := diffTermsPage(page, blocks[0]); err != nil {
		t.Error(err)
	}

	// covers REQ-TRM-003: CRLF line endings pass; one changed word fails, naming its line.
	if err := diffTermsPage(strings.ReplaceAll(blocks[0], "\n", "\r\n"), blocks[0]); err != nil {
		t.Errorf("CRLF line endings failed: %v", err)
	}
	changed := strings.Replace(blocks[0], "Gumbo stops doing it.", "Gumbo keeps doing it.", 1)
	want := 0
	for i, l := range strings.Split(blocks[0], "\n") {
		if strings.Contains(l, "Gumbo stops doing it.") {
			want = i + 1
		}
	}
	err = diffTermsPage(changed, blocks[0])
	if err == nil || want == 0 || !strings.Contains(err.Error(), fmt.Sprintf("line %d ", want)) {
		t.Errorf("a changed word gave %v, want an error naming line %d", err, want)
	}
	if err := diffTermsPage(blocks[0]+"more\n", blocks[0]); err == nil {
		t.Error("an added line was accepted")
	}
	if err := diffTermsPage(blocks[0][:strings.LastIndex(strings.TrimSuffix(blocks[0], "\n"), "\n")+1], blocks[0]); err == nil {
		t.Error("a missing line was accepted")
	}
}

// termsSection returns the "Within the terms" section of a README text, up to the next heading.
func termsSection(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	_, s, ok := strings.Cut(text, "\n## Within the terms\n")
	if !ok {
		return ""
	}
	s, _, _ = strings.Cut(s, "\n## ")
	return s
}

// SPEC-gumbo-terms-page SCN-002. Covers REQ-TRM-002.
func TestReadmeTermsLinksTermsPage(t *testing.T) {
	blocks, err := termsPageBlocks(readRepoFile(t, "specs/gumbo-terms-page.md"))
	if err != nil {
		t.Fatal(err)
	}
	link := strings.TrimSpace(blocks[1])
	_, rest, err := specReadmeText(readRepoFile(t, "specs/gumbo-readme-micro.md"))
	if err != nil {
		t.Fatal(err)
	}
	// covers REQ-TRM-002: the section ends with the link, as a paragraph of its own.
	for _, c := range []struct{ name, text string }{
		{"README", readREADME(t)},
		{"SPEC-gumbo-readme-micro", "\n" + rest},
	} {
		name := c.name
		s := strings.TrimSpace(termsSection(c.text))
		if s == "" {
			t.Errorf("%s has no Within the terms section", name)
			continue
		}
		if !strings.HasSuffix(s, "\n\n"+link) {
			t.Errorf("%s's Within the terms section doesn't end with the link paragraph:\n%s", name, s)
		}
	}
}

// SPEC-gumbo-terms-page SCN-003. Covers REQ-TRM-004.
func TestRoadmapTermsPageDone(t *testing.T) {
	doc := readRepoFile(t, "docs/ROADMAP.md")
	doc = strings.ReplaceAll(doc, "\r\n", "\n")
	_, now, ok := strings.Cut(doc, "## Now")
	if !ok {
		t.Fatal("ROADMAP.md has no Now section")
	}
	now, _, _ = strings.Cut(now, "\n## ")
	// covers REQ-TRM-004
	var done, contrib string
	for _, item := range strings.Split(now, "\n- ") {
		switch {
		case strings.HasPrefix(item, "**Done:**"):
			done = item
		case strings.HasPrefix(item, "**Contributor docs:**"):
			contrib = item
		}
	}
	flat := strings.Join(strings.Fields(done), " ")
	if !strings.Contains(flat, "a page on how Gumbo stays within each vendor's terms (#46)") {
		t.Errorf("Now's done list doesn't name the terms page with #46: %q", done)
	}
	if contrib == "" {
		t.Error("Now has no contributor docs item")
	}
	if strings.Contains(contrib, "#46") || strings.Contains(strings.ToLower(contrib), "terms") {
		t.Errorf("the contributor docs item still lists the terms page: %q", contrib)
	}
}
