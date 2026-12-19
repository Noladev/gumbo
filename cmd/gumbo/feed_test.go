package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// SPEC-gumbo-feed. Covers REQ-FED-008: gumbo feed in a repository with no dispatches prints a
// feed with none, from .gumbo/runs/ alone, and makes no file.
func TestFeedCommandNoDispatches(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(dir, "sub")) // the repository's top level is found from inside it

	var out bytes.Buffer
	if err := runFeed(nil, &out); err != nil {
		t.Fatal(err)
	}
	var f struct {
		Schema     string            `json:"schema"`
		Source     string            `json:"source"`
		Dispatches []json.RawMessage `json:"dispatches"`
	}
	if err := json.Unmarshal(out.Bytes(), &f); err != nil || f.Schema != "gumbo.dispatch-feed/v0" || f.Source != "runs" ||
		f.Dispatches == nil || len(f.Dispatches) != 0 {
		t.Fatalf("feed %+v (err %v):\n%s", f, err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".gumbo")); !os.IsNotExist(err) {
		t.Fatalf("gumbo feed made .gumbo: %v", err)
	}
	if err := runFeed([]string{"--since", "1h"}, &out); err == nil {
		t.Fatal("gumbo feed took a filter flag")
	}
}
