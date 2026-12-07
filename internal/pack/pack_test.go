package pack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSource(t *testing.T, skill string) string {
	t.Helper()
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{
	  "name": "demo", "version": "0.1.0", "description": "d",
	  "author": {"name": "a"}, "homepage": "h", "repository": "r", "license": "Apache-2.0",
	  "keywords": ["k"], "guards": [{"name": "no-verify", "event": "PreToolUse", "timeout": 10}]}`), 0o644))
	must(os.MkdirAll(filepath.Join(dir, "skills", "hello"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "skills", "hello", "SKILL.md"), []byte(skill), 0o644))
	return dir
}

const goodSkill = "---\r\nname: hello\r\ndescription: Say hello.\r\n---\r\n\r\nBody\r\n"

func TestBuildEmitsBothHosts(t *testing.T) {
	files, err := Build(writeSource(t, goodSkill))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".claude-plugin/plugin.json", ".antigravity-plugin/plugin.json", ".claude-plugin/hooks.json", "hooks.json", "skills/hello/SKILL.md", "README.md"} {
		if _, ok := files[p]; !ok {
			t.Fatalf("missing %s", p)
		}
	}
	if strings.Contains(string(files["skills/hello/SKILL.md"]), "\r") {
		t.Fatal("skills must be written with LF line endings")
	}

	var claude struct {
		Hooks map[string][]matcherGroup `json:"hooks"`
	}
	json.Unmarshal(files[".claude-plugin/hooks.json"], &claude)
	if g := claude.Hooks["PreToolUse"]; len(g) != 1 || g[0].Matcher != "Bash|PowerShell" || !strings.Contains(g[0].Hooks[0].Command, "--host claude-code") {
		t.Fatalf("claude hooks: %s", files[".claude-plugin/hooks.json"])
	}

	var agy map[string]map[string][]matcherGroup
	json.Unmarshal(files["hooks.json"], &agy)
	if g := agy["demo-no-verify"]["PreToolUse"]; len(g) != 1 || g[0].Matcher != "run_command" || !strings.Contains(g[0].Hooks[0].Command, "--host antigravity") {
		t.Fatalf("antigravity hooks: %s", files["hooks.json"])
	}
}

func TestBuildIsDeterministic(t *testing.T) {
	src := writeSource(t, goodSkill)
	a, _ := Build(src)
	b, _ := Build(src)
	for p := range a {
		if string(a[p]) != string(b[p]) {
			t.Fatalf("%s differs between builds", p)
		}
	}
}

func TestBuildRejectsHostSpecificSkillKeys(t *testing.T) {
	_, err := Build(writeSource(t, "---\nname: hello\ndescription: d\nmodel: opus\n---\n"))
	if err == nil || !strings.Contains(err.Error(), `"model"`) {
		t.Fatalf("want rejection of host-specific key, got %v", err)
	}
	_, err = Build(writeSource(t, "---\nname: other\ndescription: d\n---\n"))
	if err == nil || !strings.Contains(err.Error(), "folder name") {
		t.Fatalf("want name/folder mismatch error, got %v", err)
	}
}

func TestWriteAndCheck(t *testing.T) {
	files, _ := Build(writeSource(t, goodSkill))
	out := filepath.Join(t.TempDir(), "plugins", "demo")
	if drift, _ := Check(out, files); len(drift) == 0 {
		t.Fatal("empty output dir should report missing files")
	}
	if err := Write(out, files); err != nil {
		t.Fatal(err)
	}
	if drift, _ := Check(out, files); len(drift) != 0 {
		t.Fatalf("fresh output should not drift: %v", drift)
	}
	// CRLF rewrite (as autocrlf would do) is not drift; a stray file and an edit are.
	p := filepath.Join(out, "hooks.json")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.ReplaceAll(string(b), "\n", "\r\n")), 0o644)
	if drift, _ := Check(out, files); len(drift) != 0 {
		t.Fatalf("CRLF should not count as drift: %v", drift)
	}
	os.WriteFile(filepath.Join(out, "stray.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(out, "README.md"), []byte("edited"), 0o644)
	drift, _ := Check(out, files)
	if strings.Join(drift, ",") != "changed: README.md,extra:   stray.txt" {
		t.Fatalf("drift = %v", drift)
	}
	// Write repairs it, including removing the stray file.
	Write(out, files)
	if drift, _ := Check(out, files); len(drift) != 0 {
		t.Fatalf("Write should repair drift: %v", drift)
	}
}

func TestBuildWithoutGuardsShipsNoHooks(t *testing.T) {
	dir := writeSource(t, goodSkill)
	raw, _ := os.ReadFile(filepath.Join(dir, "plugin.json"))
	noGuards := strings.Replace(string(raw), `"guards": [{"name": "no-verify", "event": "PreToolUse", "timeout": 10}]`, `"guards": []`, 1)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(noGuards), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := Build(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".claude-plugin/hooks.json", "hooks.json"} {
		if _, ok := files[p]; ok {
			t.Errorf("guardless plugin still emits %s", p)
		}
	}
	if strings.Contains(string(files[".claude-plugin/plugin.json"]), `"hooks"`) {
		t.Errorf("guardless Claude manifest names hooks: %s", files[".claude-plugin/plugin.json"])
	}
	if strings.Contains(string(files["README.md"]), "gumbo") && strings.Contains(string(files["README.md"]), "PATH") {
		t.Errorf("guardless README mentions the hook binary:\n%s", files["README.md"])
	}
}

// SPEC-gumbo-check-hook SCN-006. Covers REQ-PCK-001, REQ-PCK-002, REQ-PCK-003.
func TestBuildAfterToolGuardWithArgs(t *testing.T) {
	dir := writeSource(t, goodSkill)
	guard := func(args string) {
		os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{
		  "name": "demo", "version": "0.1.0", "description": "d",
		  "author": {"name": "a"}, "homepage": "h", "repository": "r", "license": "Apache-2.0",
		  "keywords": ["k"], "guards": [{"name": "check-after-edit", "event": "PostToolUse", "timeout": 30,
		  "args": `+args+`}]}`), 0o644)
	}
	guard(`["--paths", "specs,decisions", "--only-if", "roux.yaml", "--", "roux", "check"]`)
	files, err := Build(dir)
	if err != nil {
		t.Fatal(err)
	}
	var claude struct {
		Hooks map[string][]matcherGroup `json:"hooks"`
	}
	json.Unmarshal(files[".claude-plugin/hooks.json"], &claude)
	g := claude.Hooks["PostToolUse"]
	if len(g) != 1 || g[0].Matcher != "Write|Edit|MultiEdit|NotebookEdit" ||
		g[0].Hooks[0].Command != "gumbo hook check-after-edit --host claude-code --paths specs,decisions --only-if roux.yaml -- roux check" {
		t.Fatalf("claude hooks: %s", files[".claude-plugin/hooks.json"])
	}
	var agy map[string]map[string][]matcherGroup
	json.Unmarshal(files["hooks.json"], &agy)
	a := agy["demo-check-after-edit"]["PostToolUse"]
	if len(a) != 1 || a[0].Matcher != "write_file|edit_file" ||
		a[0].Hooks[0].Command != "gumbo hook check-after-edit --host antigravity --paths specs,decisions --only-if roux.yaml -- roux check" {
		t.Fatalf("antigravity hooks: %s", files["hooks.json"])
	}

	for _, bad := range []string{`["--", "roux", "check;", "rm"]`, `["--", "$(x)"]`, `["a b"]`, `[""]`} {
		guard(bad)
		if _, err := Build(dir); err == nil {
			t.Errorf("args %s were accepted", bad)
		}
	}
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name": "demo", "version": "0.1.0", "description": "d",
	  "author": {"name": "a"}, "homepage": "h", "repository": "r", "license": "Apache-2.0", "keywords": ["k"],
	  "guards": [{"name": "check-after-edit", "event": "PreToolUse", "timeout": 30, "args": ["--paths", "s", "--", "x"]}]}`), 0o644)
	if _, err := Build(dir); err == nil {
		t.Error("check-after-edit was packed on the wrong event")
	}
}
