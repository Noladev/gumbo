package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SPEC-gumbo-check-quotes SCN-003. Covers REQ-QOT-003.
func TestRoadmapCheckQuotesDone(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "ROADMAP.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(b), "\r\n", "\n")
	_, now, ok := strings.Cut(doc, "## Now")
	if !ok {
		t.Fatal("ROADMAP.md has no Now section")
	}
	now, _, _ = strings.Cut(now, "\n## ")
	var done string
	for _, item := range strings.Split(now, "\n- ") {
		if strings.HasPrefix(item, "**Done:**") {
			done = item
		} else if strings.Contains(item, "#42") || strings.Contains(strings.ToLower(item), "quotes") {
			t.Errorf("check lines with quotes still listed as open: %q", item)
		}
	}
	if !strings.Contains(done, "check lines with quotes on Windows") || !strings.Contains(done, "(#42)") {
		t.Errorf("Now's done list doesn't name check lines with quotes and #42: %q", done)
	}
}
