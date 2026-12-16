package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestMain puts a stand-in gumbo executable on PATH, as a dispatch needs one for its author
// (REQ-ACK-004). The author engines here are fakes, so it never runs.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gumbo-path-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	name := "gumbo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// SPEC-gumbo-author-checks SCN-001.
// covers REQ-ACK-001
func TestChecksLocked(t *testing.T) {
	dir := repo(t, topCheck+"\n")
	raw, err := os.ReadFile(filepath.Join(dir, ".gumbo", "checks"))
	if err != nil {
		t.Fatal(err)
	}
	locked := Hash(raw)
	checks := func() (int, string) {
		var out bytes.Buffer
		code, err := Checks(context.Background(), dir, true, false, locked, 0, &out)
		if err != nil {
			t.Fatal(err)
		}
		return code, out.String()
	}

	if code, out := checks(); code != ChecksPass || !strings.Contains(out, "ok   "+topCheck) {
		t.Fatalf("with the lock: code %d, output:\n%s", code, out)
	}

	changed := topCheck + "\n" + failCheck + "\n"
	write(t, filepath.Join(dir, ".gumbo", "checks"), changed)
	code, out := checks()
	if code != 2 || !strings.Contains(out, "check list changed") || !strings.Contains(out, locked) ||
		!strings.Contains(out, Hash([]byte(changed))) {
		t.Fatalf("after an edit: code %d, output:\n%s", code, out)
	}
	if strings.Contains(out, "ok ") || strings.Contains(out, "FAIL") || strings.Contains(out, "passed") {
		t.Fatalf("a check ran after the list changed:\n%s", out)
	}
}

// SPEC-gumbo-author-checks SCN-002.
// covers REQ-ACK-002, REQ-ACK-003
func TestDispatchAuthorGetsOneCommand(t *testing.T) {
	const other = "git --version"
	for _, realHome := range []bool{false, true} {
		dir := repo(t, passCheck+"\n"+other+"\n")
		author := &fake{id: "author", do: writes("pass.txt")}
		r, err := Run(context.Background(), Config{Repo: dir, SpecPath: "specs/a.md", RealHome: realHome,
			Author: author, Judge: &fake{id: "judge", verdict: approve}})
		if err != nil {
			t.Fatal(err)
		}
		if r.Code != Ready || len(author.reqs) != 1 {
			t.Fatalf("real home %v: code %d, refused %q, author runs %d", realHome, r.Code, r.Refused, len(author.reqs))
		}
		want := "gumbo checks --run --locked " + r.Hash
		if realHome {
			want += " --real-home"
		}
		req := author.reqs[0]
		if len(req.AllowCommands) != 1 || req.AllowCommands[0] != want {
			t.Fatalf("real home %v: allowed %q, want only %q", realHome, req.AllowCommands, want)
		}
		if !strings.Contains(req.Prompt, "The only command you may run is this one, and no other:\n    "+want+"\n") ||
			!strings.Contains(req.Prompt, "    "+passCheck+"\n") || !strings.Contains(req.Prompt, "    "+other+"\n") {
			t.Fatalf("real home %v: prompt:\n%s", realHome, req.Prompt)
		}
	}
}

// SPEC-gumbo-author-checks SCN-003.
// covers REQ-ACK-004
func TestDispatchNeedsGumboOnPath(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	gitExe, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// Only git's folder: git still runs, and gumbo isn't there.
	t.Setenv("PATH", filepath.Dir(gitExe))
	if _, err := exec.LookPath("gumbo"); err == nil {
		t.Skip("gumbo sits beside git, so no PATH here lacks it")
	}
	author := &fake{id: "author", do: writes("pass.txt")}
	r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0)
	if r.Code != NotStarted || len(author.reqs) != 0 || !strings.Contains(r.Refused, "the author runs the checks through `gumbo` on PATH") {
		t.Fatalf("code %d, refused %q, author runs %d", r.Code, r.Refused, len(author.reqs))
	}
	if _, err := os.Stat(filepath.Join(dir, ".gumbo", "worktrees")); err == nil {
		t.Fatal("a worktree was created")
	}
}
