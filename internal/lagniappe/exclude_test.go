package lagniappe

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Noladev/gumbo/internal/engine"
)

func modified(path, line string) string {
	return "diff --git a/" + path + " b/" + path + "\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/" + path + "\n" +
		"+++ b/" + path + "\n" +
		"@@ -1 +1 @@\n" +
		"-old\n" +
		"+" + line + "\n"
}

func renamed(from, to string) string {
	return "diff --git a/" + from + " b/" + to + "\n" +
		"similarity index 100%\n" +
		"rename from " + from + "\n" +
		"rename to " + to + "\n"
}

const approve = `{"decision":"approve","reasons":[],"notes":[]}`

func judgeDiff(t *testing.T, f *fake, diff string, exclude ...string) Outcome {
	t.Helper()
	out := Judge(context.Background(), f, engine.Info{}, Input{SpecPath: "specs/x.md", Spec: "spec text", Diff: diff, Exclude: exclude})
	if err := out.Record.Validate(); err != nil {
		t.Fatalf("run record is invalid: %v", err)
	}
	return out
}

// Covers REQ-EXC-003.
func TestExcludedGlobs(t *testing.T) {
	cases := []struct {
		glob, file string
		want       bool
	}{
		// No "/": a file name in any folder.
		{"*.snap", "a.snap", true},
		{"*.snap", "ui/__snapshots__/a.snap", true},
		{"*.snap", "ui/a.snap.txt", false},
		{"big.json", "testdata/big.json", true},
		{"testdata", "testdata/big.json", false}, // a name matches files, not folders
		// A "/" inside: the whole path, with * staying within one folder.
		{"ui/*.snap", "ui/a.snap", true},
		{"ui/*.snap", "ui/__snapshots__/a.snap", false},
		{"ui/*.snap", "web/ui/a.snap", false},
		{"*/big.json", "testdata/big.json", true},
		{"*/big.json", "a/testdata/big.json", false},
		// Ending in "/": everything under that folder, from the top level.
		{"testdata/", "testdata/big.json", true},
		{"testdata/", "testdata/deep/er/big.json", true},
		{"testdata/", "app/testdata/big.json", false},
		{"testdata/", "testdata", false},
		{"testdata/", "testdata2/big.json", false},
		{"ui/__snapshots__/", "ui/__snapshots__/a.snap", true},
		{"ui/__snapshots__/", "ui/a.snap", false},
		{"test*/", "testdata/big.json", true},
	}
	for _, c := range cases {
		if got := Excluded(c.glob, c.file); got != c.want {
			t.Errorf("Excluded(%q, %q) = %v, want %v", c.glob, c.file, got, c.want)
		}
	}
	for _, bad := range []string{"", "/", "[a"} {
		if CheckGlob(bad) == nil {
			t.Errorf("CheckGlob(%q) accepted it", bad)
		}
	}
	if err := CheckGlob("testdata/"); err != nil {
		t.Errorf("CheckGlob(testdata/): %v", err)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-001. Covers REQ-EXC-001, REQ-EXC-003, REQ-EXC-005.
func TestExcludeLeavesFixturesOut(t *testing.T) {
	diff := modified("app/main.go", "main-change") + modified("testdata/big.json", "json-change") +
		modified("ui/__snapshots__/a.snap", "snap-change")
	f := &fake{res: structured(approve)}
	out := judgeDiff(t, f, diff, "testdata/", "*.snap")
	if !f.ran || !out.Approved {
		t.Fatalf("ran %v, approved %v", f.ran, out.Approved)
	}
	p := f.got.Prompt
	if !strings.Contains(p, "app/main.go") || !strings.Contains(p, "main-change") {
		t.Fatalf("the judge's diff lost app/main.go:\n%s", p)
	}
	for _, gone := range []string{"testdata/big.json", "json-change", "a.snap", "snap-change"} {
		if strings.Contains(p, gone) {
			t.Fatalf("the judge's diff still has %q:\n%s", gone, p)
		}
	}
	if got, want := out.Record.Subject.Excluded, []string{"testdata/big.json", "ui/__snapshots__/a.snap"}; !slices.Equal(got, want) {
		t.Fatalf("record lists %q, want %q", got, want)
	}

	// Without --exclude the diff is judged whole and the record lists nothing.
	f = &fake{res: structured(approve)}
	out = judgeDiff(t, f, diff)
	if !strings.Contains(f.got.Prompt, "json-change") || len(out.Record.Subject.Excluded) != 0 {
		t.Fatalf("no globs: excluded %q", out.Record.Subject.Excluded)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-002. Covers REQ-EXC-004, REQ-EXC-005.
func TestExcludeRenamedFile(t *testing.T) {
	diff := modified("app/main.go", "main-change") + renamed("testdata/old.json", "data/new.json")
	f := &fake{res: structured(approve)}
	out := judgeDiff(t, f, diff, "testdata/") // the old path matches
	if strings.Contains(f.got.Prompt, "new.json") || !strings.Contains(f.got.Prompt, "main-change") {
		t.Fatalf("judge's diff:\n%s", f.got.Prompt)
	}
	if got := out.Record.Subject.Excluded; !slices.Equal(got, []string{"data/new.json"}) {
		t.Fatalf("record lists %q, want data/new.json", got)
	}

	f = &fake{res: structured(approve)}
	out = judgeDiff(t, f, diff, "data/") // the new path matches
	if strings.Contains(f.got.Prompt, "old.json") {
		t.Fatalf("judge's diff:\n%s", f.got.Prompt)
	}
	if got := out.Record.Subject.Excluded; !slices.Equal(got, []string{"data/new.json"}) {
		t.Fatalf("record lists %q, want data/new.json", got)
	}
}

// Covers REQ-EXC-001, REQ-EXC-005: added, deleted and binary files, and paths git quotes.
func TestExcludeReadsEveryKindOfFile(t *testing.T) {
	added := "diff --git a/testdata/new.json b/testdata/new.json\nnew file mode 100644\nindex 0000000..1111111\n--- /dev/null\n+++ b/testdata/new.json\n@@ -0,0 +1 @@\n+{}\n"
	deleted := "diff --git a/testdata/gone.json b/testdata/gone.json\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/testdata/gone.json\n+++ /dev/null\n@@ -1 +0,0 @@\n-{}\n"
	binary := "diff --git a/testdata/pic.png b/testdata/pic.png\nindex 1111111..2222222 100644\nBinary files a/testdata/pic.png and b/testdata/pic.png differ\n"
	spaced := "diff --git a/testdata/a b/c.json b/testdata/a b/c.json\nindex 1111111..2222222 100644\n--- a/testdata/a b/c.json\t\n+++ b/testdata/a b/c.json\t\n@@ -1 +1 @@\n-x\n+y\n"
	quoted := "diff --git \"a/testdata/caf\\303\\251.json\" \"b/testdata/caf\\303\\251.json\"\nindex 1111111..2222222 100644\n--- \"a/testdata/caf\\303\\251.json\"\n+++ \"b/testdata/caf\\303\\251.json\"\n@@ -1 +1 @@\n-x\n+y\n"
	// A changed line that looks like a file header's path line must not be read as one.
	tricky := "diff --git a/app/notes.txt b/app/notes.txt\nindex 1111111..2222222 100644\n--- a/app/notes.txt\n+++ b/app/notes.txt\n@@ -1,2 +1,2 @@\n--- a/testdata/x\n+++ b/testdata/x\n"

	kept, left, remaining := Exclude(added+deleted+binary+spaced+quoted+tricky, []string{"testdata/"})
	want := []string{"testdata/new.json", "testdata/gone.json", "testdata/pic.png", "testdata/a b/c.json", "testdata/café.json"}
	if !slices.Equal(left, want) {
		t.Fatalf("left out %q, want %q", left, want)
	}
	if remaining != 1 || kept != tricky {
		t.Fatalf("remaining %d, kept:\n%s", remaining, kept)
	}
}

// SPEC-gumbo-lagniappe-exclude SCN-003. Covers REQ-EXC-006.
func TestExcludeNothingLeft(t *testing.T) {
	f := &fake{res: structured(approve)}
	out := judgeDiff(t, f, modified("testdata/big.json", "json-change"), "testdata/")
	if f.ran {
		t.Fatal("the judge ran with nothing to judge")
	}
	if out.Approved || !strings.Contains(out.Blocked, "nothing was left to judge") {
		t.Fatalf("approved %v, blocked %q", out.Approved, out.Blocked)
	}
	r := out.Record
	if r.Result.Status != "skipped" || r.Verdict != nil || !slices.Equal(r.Subject.Excluded, []string{"testdata/big.json"}) {
		t.Fatalf("record: %+v, verdict %v, excluded %q", r.Result, r.Verdict, r.Subject.Excluded)
	}
}
