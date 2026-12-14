package lagniappe

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/engine"
)

// workspace writes files (slash paths) under a temporary folder and returns it.
func workspace(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// SPEC-gumbo-lagniappe-context SCN-001. Covers REQ-JCX-001, REQ-JCX-004.
func TestPromptHoldsChangedFiles(t *testing.T) {
	dir := workspace(t, map[string]string{
		"app/main.go":  "package app\n\nfunc Main() { helper() }\n",
		"app/new.go":   "package app\n\nfunc helper() {}\n",
		"app/other.go": "package app // untouched\n",
	})
	diff := "diff --git a/app/main.go b/app/main.go\n--- a/app/main.go\n+++ b/app/main.go\n" +
		"@@ -1,3 +1,3 @@\n package app\n \n-func Main() {}\n+func Main() { helper() }\n" +
		"diff --git a/app/new.go b/app/new.go\nnew file mode 100644\n--- /dev/null\n+++ b/app/new.go\n" +
		"@@ -0,0 +1,3 @@\n+package app\n+\n+func helper() {}\n" +
		"diff --git a/app/gone.go b/app/gone.go\ndeleted file mode 100644\n--- a/app/gone.go\n+++ /dev/null\n" +
		"@@ -1 +0,0 @@\n-package app\n"
	f := &fake{res: structured(`{"decision":"approve","reasons":[],"notes":[]}`)}
	Judge(context.Background(), f, engine.Info{}, Input{SpecPath: "s.md", Spec: "S", Diff: diff, Dir: dir})
	p := f.got.Prompt
	for _, want := range []string{
		"<file path=\"app/main.go\">\npackage app\n\nfunc Main() { helper() }\n</file>",
		"<file path=\"app/new.go\">\npackage app\n\nfunc helper() {}\n</file>",
		"You can't run commands. The spec, the diff and the files given above are what you have to judge with",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, p)
		}
	}
	for _, not := range []string{"app/other.go", `<file path="app/gone.go"`} {
		if strings.Contains(p, not) {
			t.Fatalf("prompt holds %q:\n%s", not, p)
		}
	}

	// A spec review has no diff, so no files and no such line.
	if p := Prompt(Input{SpecPath: "s.md", Spec: "S", Dir: dir}); strings.Contains(p, "<file ") || strings.Contains(p, "run commands") {
		t.Fatalf("spec prompt: %s", p)
	}
}

// Covers REQ-JCX-001: a renamed file goes under its new path.
func TestPromptRenamedFileUnderNewPath(t *testing.T) {
	dir := workspace(t, map[string]string{"app/renamed.go": "package app // moved\n"})
	diff := "diff --git a/app/old.go b/app/renamed.go\nsimilarity index 90%\nrename from app/old.go\nrename to app/renamed.go\n" +
		"--- a/app/old.go\n+++ b/app/renamed.go\n@@ -1 +1 @@\n-package app\n+package app // moved\n"
	p := Prompt(Input{SpecPath: "s.md", Spec: "S", Diff: diff, Dir: dir})
	if !strings.Contains(p, "<file path=\"app/renamed.go\">\npackage app // moved\n</file>") || strings.Contains(p, `<file path="app/old.go"`) {
		t.Fatalf("renamed file: %s", p)
	}
}

// SPEC-gumbo-lagniappe-context SCN-002. Covers REQ-JCX-002, REQ-JCX-003.
func TestPromptBinaryAndExcludedFiles(t *testing.T) {
	dir := workspace(t, map[string]string{
		"app/main.go":       "package app // main\n",
		"logo.png":          "\x89PNG-BYTES",
		"testdata/big.json": `{"big":true}`,
	})
	diff := "diff --git a/app/main.go b/app/main.go\n--- a/app/main.go\n+++ b/app/main.go\n" +
		"@@ -1 +1 @@\n-package app\n+package app // main\n" +
		"diff --git a/logo.png b/logo.png\nindex 1111111..2222222 100644\nBinary files a/logo.png and b/logo.png differ\n" +
		"diff --git a/testdata/big.json b/testdata/big.json\n--- a/testdata/big.json\n+++ b/testdata/big.json\n" +
		"@@ -1 +1 @@\n-{}\n+{\"big\":true}\n"
	f := &fake{res: structured(`{"decision":"approve","reasons":[],"notes":[]}`)}
	Judge(context.Background(), f, engine.Info{}, Input{SpecPath: "s.md", Spec: "S", Diff: diff, Dir: dir, Exclude: []string{"testdata/"}})
	p := f.got.Prompt
	if !strings.Contains(p, `<file path="logo.png" binary="true"/>`) || strings.Contains(p, "PNG-BYTES") {
		t.Fatalf("binary file not named, or its bytes included:\n%s", p)
	}
	if !strings.Contains(p, "<file path=\"app/main.go\">\npackage app // main\n</file>") {
		t.Fatalf("changed file's text missing:\n%s", p)
	}
	if strings.Contains(p, "testdata/big.json") || strings.Contains(p, `"big"`) {
		t.Fatalf("excluded file named or included:\n%s", p)
	}
}
