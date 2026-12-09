package lagniappe

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/engine"
)

const (
	mainDiff = `diff --git a/app/main.go b/app/main.go
index 1111111..2222222 100644
--- a/app/main.go
+++ b/app/main.go
@@ -1,3 +1,3 @@
 package main
-var a = 1
+var a = 2
 func main() {}
`
	bigDiff = `diff --git a/testdata/big.json b/testdata/big.json
index 3333333..4444444 100644
--- a/testdata/big.json
+++ b/testdata/big.json
@@ -1 +1 @@
-{"n":1}
+{"n":2}
`
	snapDiff = `diff --git a/ui/__snapshots__/a.snap b/ui/__snapshots__/a.snap
new file mode 100644
index 0000000..5555555
--- /dev/null
+++ b/ui/__snapshots__/a.snap
@@ -0,0 +1 @@
+snapshot
`
	renameDiff = `diff --git a/testdata/old.json b/data/new.json
similarity index 100%
rename from testdata/old.json
rename to data/new.json
`
)

func judgeDiff(t *testing.T, f *fake, diff string, globs ...string) Outcome {
	t.Helper()
	out := Judge(context.Background(), f, engine.Info{}, Input{SpecPath: "specs/x.md", Spec: "spec text", Diff: diff, Exclude: globs})
	if err := out.Record.Validate(); err != nil {
		t.Fatalf("run record is invalid: %v", err)
	}
	return out
}

func approving() *fake {
	return &fake{res: structured(`{"decision":"approve","reasons":[],"notes":[]}`)}
}

// SPEC-gumbo-lagniappe-exclude SCN-001. Covers REQ-EXC-001, REQ-EXC-002, REQ-EXC-003, REQ-EXC-005.
func TestExcludeLeavesFixturesOut(t *testing.T) {
	f := approving()
	out := judgeDiff(t, f, bigDiff+mainDiff+snapDiff, "testdata/", "*.snap")
	if !f.ran || !out.Approved || out.Record.Action != "diff-review" {
		t.Fatalf("ran %v, outcome %+v", f.ran, out)
	}
	p := f.got.Prompt
	if !strings.Contains(p, "<diff>\n"+strings.TrimSpace(mainDiff)+"\n</diff>") {
		t.Fatalf("the judge's diff isn't just app/main.go:\n%s", p)
	}
	for _, gone := range []string{"big.json", "a.snap", `{"n":2}`, "+snapshot"} {
		if strings.Contains(p, gone) {
			t.Errorf("the judge's prompt still holds %q", gone)
		}
	}
	want := []string{"testdata/big.json", "ui/__snapshots__/a.snap"}
	if got := out.Record.Subject.Excluded; !reflect.DeepEqual(got, want) {
		t.Fatalf("record lists %q, want %q", got, want)
	}

	// No globs: the whole diff is judged and nothing is listed.
	f = approving()
	out = judgeDiff(t, f, bigDiff+mainDiff)
	if !strings.Contains(f.got.Prompt, "big.json") || len(out.Record.Subject.Excluded) != 0 {
		t.Fatalf("without --exclude: excluded %q", out.Record.Subject.Excluded)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-002. Covers REQ-EXC-004, REQ-EXC-005.
func TestExcludeRenamedFile(t *testing.T) {
	for name, glob := range map[string]string{"old path": "testdata/", "new path": "data/"} {
		f := approving()
		out := judgeDiff(t, f, mainDiff+renameDiff, glob)
		if !f.ran || strings.Contains(f.got.Prompt, "new.json") || !strings.Contains(f.got.Prompt, "+++ b/app/main.go") {
			t.Fatalf("%s: ran %v, prompt:\n%s", name, f.ran, f.got.Prompt)
		}
		if got := out.Record.Subject.Excluded; !reflect.DeepEqual(got, []string{"data/new.json"}) {
			t.Fatalf("%s: record lists %q, want the new path", name, got)
		}
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-003. Covers REQ-EXC-006.
func TestExcludeEverythingSkips(t *testing.T) {
	f := approving()
	out := judgeDiff(t, f, bigDiff, "testdata/")
	if f.ran {
		t.Fatal("the judge ran with nothing to judge")
	}
	if out.Approved || out.Record.Verdict != nil || out.Record.Result.Status != "skipped" {
		t.Fatalf("outcome %+v, result %+v", out, out.Record.Result)
	}
	if !strings.Contains(out.Blocked, "nothing left to judge") || !strings.Contains(out.Record.Result.Summary, "nothing left to judge") {
		t.Fatalf("blocked %q, summary %q", out.Blocked, out.Record.Result.Summary)
	}
	if got := out.Record.Subject.Excluded; !reflect.DeepEqual(got, []string{"testdata/big.json"}) {
		t.Fatalf("record lists %q", got)
	}
}

// Covers REQ-EXC-003.
func TestMatches(t *testing.T) {
	cases := []struct {
		glob, file string
		want       bool
	}{
		// no "/": a file name in any folder
		{"*.snap", "a.snap", true},
		{"*.snap", "ui/__snapshots__/a.snap", true},
		{"*.snap", "ui/a.snap.txt", false},
		{"big.json", "testdata/deep/big.json", true},
		{"testdata", "testdata/big.json", false},
		// ending in "/": every file at any depth under the folder, from the top level
		{"testdata/", "testdata/big.json", true},
		{"testdata/", "testdata/a/b/c.json", true},
		{"testdata/", "app/testdata/big.json", false},
		{"testdata/", "testdata", false},
		{"testdata/", "testdata2/big.json", false},
		{"ui/__snapshots__/", "ui/__snapshots__/a.snap", true},
		{"pkg/*/testdata/", "pkg/api/testdata/x/y.json", true},
		{"pkg/*/testdata/", "pkg/api/v2/testdata/y.json", false},
		// "*" stays within one folder
		{"app/*.json", "app/a.json", true},
		{"app/*.json", "app/sub/a.json", false},
		{"*/a.json", "app/a.json", true},
		{"*/a.json", "app/sub/a.json", false},
	}
	for _, c := range cases {
		if got := Matches(c.glob, c.file); got != c.want {
			t.Errorf("Matches(%q, %q) = %v, want %v", c.glob, c.file, got, c.want)
		}
	}
}

// Covers REQ-EXC-001, REQ-EXC-005: the shapes a diff's files come in.
func TestExcludeDiffShapes(t *testing.T) {
	deleted := `diff --git a/testdata/gone.json b/testdata/gone.json
deleted file mode 100644
index 3333333..0000000
--- a/testdata/gone.json
+++ /dev/null
@@ -1 +0,0 @@
-{"n":1}
`
	binary := `diff --git a/testdata/img one.png b/testdata/img one.png
index 3333333..4444444 100644
Binary files a/testdata/img one.png and b/testdata/img one.png differ
`
	quoted := `diff --git "a/testdata/t\303\251.json" "b/testdata/t\303\251.json"
index 3333333..4444444 100644
--- "a/testdata/t\303\251.json"
+++ "b/testdata/t\303\251.json"
@@ -1 +1 @@
-1
+2
`
	// A removed line reading "-- a/testdata/x" looks like a file header, and isn't one.
	tricky := `diff --git a/app/notes.txt b/app/notes.txt
index 3333333..4444444 100644
--- a/app/notes.txt
+++ b/app/notes.txt
@@ -1,2 +1,2 @@
--- a/testdata/x
+++ b/testdata/x
 kept
`
	kept, excluded, left := Exclude(deleted+mainDiff+binary+quoted+tricky, []string{"testdata/"})
	if kept != mainDiff+tricky || left != 2 {
		t.Fatalf("left %d files:\n%s", left, kept)
	}
	want := []string{"testdata/gone.json", "testdata/img one.png", "testdata/té.json"}
	if !reflect.DeepEqual(excluded, want) {
		t.Fatalf("excluded %q, want %q", excluded, want)
	}

	// A plain unified diff, with no "diff --git" lines.
	plain := "--- a/app/main.go\t2026-01-01\n+++ b/app/main.go\t2026-01-02\n@@ -1 +1 @@\n-a\n+b\n" +
		"--- a/testdata/big.json\n+++ b/testdata/big.json\n@@ -1 +1 @@\n-1\n+2\n"
	kept, excluded, left = Exclude(plain, []string{"*.json"})
	if left != 1 || !strings.HasSuffix(kept, "-a\n+b\n") || !reflect.DeepEqual(excluded, []string{"testdata/big.json"}) {
		t.Fatalf("plain diff: left %d, excluded %q:\n%s", left, excluded, kept)
	}
}
