package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SPEC-gumbo-clean SCN-004. Covers REQ-CLN-008.
// docs/CONVENTIONS.md lists each of the factory's conventions.
func TestConventionsListed(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "CONVENTIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(b)), " ")
	for _, want := range []string{
		"`gumbo/` branch",
		"A dispatch's branches live until its pull request is merged or closed",
		"`Spec:` line",
		"The `approved` label starts the work, and only someone with write access may add it",
		"`gumbo:` labels",
		"`gumbo:building`",
		"`gumbo:review`",
		"`gumbo:failed`",
		"Gumbo never merges",
		"Run records stay on the person's machine",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("docs/CONVENTIONS.md doesn't say %q", want)
		}
	}
}
