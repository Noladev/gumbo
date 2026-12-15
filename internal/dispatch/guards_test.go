package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeAgy is an author that, like Antigravity CLI, takes its guards only from a plugin.
type fakeAgy struct {
	*fake
	enabled bool
	err     error
}

func (f *fakeAgy) PluginEnabled(_ context.Context, name string) (bool, error) {
	if name != PluginName {
		return false, errors.New("asked for the wrong plugin: " + name)
	}
	return f.enabled, f.err
}

// SPEC-gumbo-dispatch-guards SCN-001.
// covers REQ-GRD-001, REQ-GRD-005
func TestDispatchPassesClaudeCodeItsGuards(t *testing.T) {
	dir := repo(t, passCheck+"\n")
	author := &fake{id: "claude-code", version: "2.1.337 (Claude Code)", do: writes("pass.txt")}
	r := dispatch(t, dir, author, &fake{id: "judge", verdict: approve}, 0)
	if r.Code != Ready || len(author.reqs) != 1 {
		t.Fatalf("code %d, refused %q, author runs %d", r.Code, r.Refused, len(author.reqs))
	}
	exe, _ := os.Executable()
	exe, _ = filepath.Abs(exe)
	hooks := author.reqs[0].Hooks
	if len(hooks) != 1 {
		t.Fatalf("hooks: %+v", hooks)
	}
	h := hooks[0]
	if h.Event != "PreToolUse" || !reflect.DeepEqual(h.Tools, []string{"Bash", "PowerShell"}) || h.Command != exe ||
		!filepath.IsAbs(h.Command) || !reflect.DeepEqual(h.Args, []string{"hook", "no-verify", "--host", "claude-code"}) {
		t.Fatalf("hook: %+v (want the running executable %s)", h, exe)
	}
	if !reflect.DeepEqual(r.Guards, []string{"no-verify"}) || r.GuardSource != FromSettings {
		t.Fatalf("guards %v from %q", r.Guards, r.GuardSource)
	}
	ev, _ := os.ReadFile(r.Evidence)
	if !strings.Contains(string(ev), "- Guards for the author: `no-verify`, from per-run settings") {
		t.Fatalf("evidence doesn't name the author's guards:\n%s", ev)
	}
	if strings.Contains(string(ev), filepath.ToSlash(exe)) || strings.Contains(string(ev), exe) {
		t.Fatalf("evidence carries a local path:\n%s", ev)
	}
}

// SPEC-gumbo-dispatch-guards SCN-002.
// covers REQ-GRD-002
func TestDispatchNeedsTheAntigravityPlugin(t *testing.T) {
	for name, author := range map[string]*fakeAgy{
		"disabled":   {fake: &fake{id: "antigravity", version: "1.5.31", do: writes("pass.txt")}},
		"unreadable": {fake: &fake{id: "antigravity", version: "1.5.31", do: writes("pass.txt")}, err: errors.New("no such command")},
	} {
		dir := repo(t, passCheck+"\n")
		r, err := Run(context.Background(), Config{Repo: dir, SpecPath: "specs/a.md", Author: author, Judge: &fake{id: "judge", verdict: approve}})
		if err != nil {
			t.Fatal(err)
		}
		if r.Code != 2 || len(author.reqs) != 0 ||
			!strings.Contains(r.Refused, "the Gumbo plugin must be installed and enabled in Antigravity") {
			t.Errorf("%s: code %d, refused %q, author runs %d", name, r.Code, r.Refused, len(author.reqs))
		}
		if _, err := os.Stat(filepath.Join(dir, ".gumbo", "worktrees")); err == nil {
			t.Errorf("%s: a worktree was created", name)
		}
	}

	// Enabled: the author runs with no per-run hooks, and the evidence says the plugin gave them.
	dir := repo(t, passCheck+"\n")
	author := &fakeAgy{fake: &fake{id: "antigravity", version: "1.5.31", do: writes("pass.txt")}, enabled: true}
	r, err := Run(context.Background(), Config{Repo: dir, SpecPath: "specs/a.md", Author: author, Judge: &fake{id: "judge", verdict: approve}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Code != Ready || len(author.reqs) != 1 || len(author.reqs[0].Hooks) != 0 {
		t.Fatalf("code %d, refused %q, runs %d", r.Code, r.Refused, len(author.reqs))
	}
	ev, _ := os.ReadFile(r.Evidence)
	if !strings.Contains(string(ev), "- Guards for the author: `no-verify`, from the Gumbo plugin") { // covers REQ-GRD-005
		t.Fatalf("evidence doesn't say the plugin gave the guards:\n%s", ev)
	}
}

// SPEC-gumbo-dispatch-guards SCN-004.
// covers REQ-GRD-004
func TestDispatchRefusesOldEngines(t *testing.T) {
	cases := map[string]struct {
		author *fake
		want   []string
	}{
		"old claude":      {&fake{id: "claude-code", version: "2.1.300 (Claude Code)"}, []string{"2.1.300", "2.1.337"}},
		"no version":      {&fake{id: "claude-code"}, []string{"couldn't read", "2.1.337"}},
		"old antigravity": {&fake{id: "antigravity", version: "1.5.30"}, []string{"1.5.30", "1.5.31"}},
	}
	for name, c := range cases {
		dir := repo(t, passCheck+"\n")
		r := dispatch(t, dir, c.author, &fake{id: "judge", verdict: approve}, 0)
		if r.Code != 2 || len(c.author.reqs) != 0 {
			t.Errorf("%s: code %d, refused %q, author runs %d", name, r.Code, r.Refused, len(c.author.reqs))
		}
		for _, w := range c.want {
			if !strings.Contains(r.Refused, w) {
				t.Errorf("%s: refusal %q doesn't name %q", name, r.Refused, w)
			}
		}
	}
}

// SPEC-gumbo-dispatch-guards SCN-005.
// covers REQ-GRD-006
func TestEnginesDocSaysDispatchPassesGuards(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "ENGINES.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Join(strings.Fields(string(b)), " ")
	want := "- **A dispatch passes Gumbo's guards itself.** Claude Code gets them in per-run settings with `onFailure: block`; " +
		"Antigravity CLI loads no hooks from per-run settings, so a dispatch with it as the author requires the Gumbo plugin."
	if !strings.Contains(doc, want) {
		t.Fatalf("docs/ENGINES.md lacks the bullet: %s", want)
	}
	if strings.Contains(doc, "Gumbo's guards reach a dispatch only through a plugin the person installed.") {
		t.Fatal("docs/ENGINES.md still has the old bullet")
	}
}
