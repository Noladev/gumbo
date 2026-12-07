// Package pack turns Gumbo's one plugin source (plugin/) into a single plugin directory
// that both Claude Code and Antigravity can install:
//
//	.claude-plugin/plugin.json       Claude Code manifest
//	.antigravity-plugin/plugin.json  Antigravity manifest
//	.claude-plugin/hooks.json        Claude Code hooks (named by the Claude manifest's "hooks"
//	                                 field; kept out of hooks/ so Antigravity doesn't flag it)
//	hooks.json                       Antigravity hooks (it only loads hooks.json at the plugin root)
//	skills/<name>/...                shared, Agent Skills spec frontmatter only
//
// Output is deterministic so CI can fail when generated files drift from the source.
package pack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Noladev/gumbo/internal/hook"
)

// Source is plugin/plugin.json: host-neutral metadata plus the guards to wire up.
type Source struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Author      Author   `json:"author"`
	Homepage    string   `json:"homepage"`
	Repository  string   `json:"repository"`
	License     string   `json:"license"`
	Keywords    []string `json:"keywords"`
	Guards      []Guard  `json:"guards"`
}

type Author struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type Guard struct {
	Name    string   `json:"name"`
	Event   string   `json:"event"`
	Timeout int      `json:"timeout"`
	Args    []string `json:"args,omitempty"`
}

// safeArg keeps generated hook commands meaning the same in every shell the hosts use
// (sh, bash, PowerShell, cmd): no quoting, globbing, separators or variables.
var safeArg = regexp.MustCompile(`^[A-Za-z0-9_./,=:-]+$`)

var pluginName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Build reads the source directory and returns every generated file, keyed by
// slash-separated path relative to the output directory.
func Build(srcDir string) (map[string][]byte, error) {
	raw, err := os.ReadFile(filepath.Join(srcDir, "plugin.json"))
	if err != nil {
		return nil, err
	}
	var src Source
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&src); err != nil {
		return nil, fmt.Errorf("plugin/plugin.json: %w", err)
	}
	if !pluginName.MatchString(src.Name) {
		return nil, fmt.Errorf("plugin name %q must be lowercase words joined by hyphens", src.Name)
	}

	files := map[string][]byte{}
	put := func(p string, v any) error {
		b, err := marshal(v)
		files[p] = b
		return err
	}

	// Manifests. Both hosts accept these fields; host-only fields stay out.
	manifest := map[string]any{
		"name": src.Name, "version": src.Version, "description": src.Description,
		"author": src.Author, "homepage": src.Homepage, "repository": src.Repository,
		"license": src.License, "keywords": src.Keywords,
	}
	// A plugin without guards ships no hook files, so neither host loads an empty config.
	claudeManifest := map[string]any{}
	if len(src.Guards) > 0 {
		claudeManifest["hooks"] = "./.claude-plugin/hooks.json"
	}
	for k, v := range manifest {
		claudeManifest[k] = v
	}
	if err := put(".claude-plugin/plugin.json", claudeManifest); err != nil {
		return nil, err
	}
	if err := put(".antigravity-plugin/plugin.json", manifest); err != nil {
		return nil, err
	}

	if len(src.Guards) > 0 {
		claudeHooks, agyHooks, err := hooks(src)
		if err != nil {
			return nil, err
		}
		if err := put(".claude-plugin/hooks.json", claudeHooks); err != nil {
			return nil, err
		}
		if err := put("hooks.json", agyHooks); err != nil {
			return nil, err
		}
	}

	if err := skills(filepath.Join(srcDir, "skills"), files); err != nil {
		return nil, err
	}
	files["README.md"] = []byte(readme(src))
	return files, nil
}

type handler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

type matcherGroup struct {
	Matcher string    `json:"matcher"`
	Hooks   []handler `json:"hooks"`
}

func hooks(src Source) (claude, agy any, err error) {
	claudeEvents := map[string][]matcherGroup{}
	agyGroups := map[string]any{}
	for _, g := range src.Guards {
		guard, ok := hook.Lookup(g.Name)
		if !ok {
			return nil, nil, fmt.Errorf("guard %q is not registered in internal/hook (have: %s)", g.Name, strings.Join(hook.Names(), ", "))
		}
		if g.Event != guard.Event {
			return nil, nil, fmt.Errorf("guard %q runs on %s, not %q", g.Name, guard.Event, g.Event)
		}
		if guard.After == nil && len(g.Args) > 0 {
			return nil, nil, fmt.Errorf("guard %q takes no args", g.Name)
		}
		for _, a := range g.Args {
			if !safeArg.MatchString(a) {
				return nil, nil, fmt.Errorf("guard %q: arg %q may only use letters, digits and _ . / , = : -", g.Name, a)
			}
		}
		suffix := ""
		if len(g.Args) > 0 {
			suffix = " " + strings.Join(g.Args, " ")
		}
		for _, host := range []hook.Host{hook.ClaudeCode, hook.Antigravity} {
			var names []string
			for _, k := range guard.Kinds {
				names = append(names, hook.Tools[host][k]...)
			}
			h := handler{Type: "command", Command: fmt.Sprintf("gumbo hook %s --host %s%s", g.Name, host, suffix), Timeout: g.Timeout}
			group := matcherGroup{Matcher: strings.Join(names, "|"), Hooks: []handler{h}}
			if host == hook.ClaudeCode {
				claudeEvents[g.Event] = append(claudeEvents[g.Event], group)
			} else {
				key := src.Name + "-" + g.Name
				if _, dup := agyGroups[key]; dup {
					return nil, nil, fmt.Errorf("guard %q is listed twice", g.Name)
				}
				agyGroups[key] = map[string]any{g.Event: []matcherGroup{group}}
			}
		}
	}
	claude = map[string]any{
		"description": "Gumbo guardrails. Generated by `gumbo pack`; edit plugin/ instead.",
		"hooks":       claudeEvents,
	}
	return claude, agyGroups, nil
}

// Frontmatter keys allowed by the Agent Skills spec. Anything else is host-specific and
// would make a skill behave differently across hosts, so pack refuses it.
var specKeys = map[string]bool{"name": true, "description": true, "license": true, "compatibility": true, "metadata": true, "allowed-tools": true}

var frontmatterKey = regexp.MustCompile(`^([A-Za-z0-9_-]+):`)

func skills(dir string, files map[string][]byte) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		skillDir := filepath.Join(dir, e.Name())
		md, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
		if err != nil {
			return fmt.Errorf("skill %s: %w", e.Name(), err)
		}
		if err := checkFrontmatter(e.Name(), md); err != nil {
			return err
		}
		err = filepath.WalkDir(skillDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			files[path.Join("skills", filepath.ToSlash(rel))] = lf(b)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkFrontmatter(dirName string, md []byte) error {
	text := string(lf(md))
	if !strings.HasPrefix(text, "---\n") {
		return fmt.Errorf("skill %s: SKILL.md must start with --- frontmatter", dirName)
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return fmt.Errorf("skill %s: unterminated frontmatter", dirName)
	}
	seen := map[string]string{}
	for _, line := range strings.Split(text[4:4+end], "\n") {
		m := frontmatterKey.FindStringSubmatch(line)
		if m == nil {
			continue // continuation or nested line
		}
		key := m[1]
		if !specKeys[key] {
			return fmt.Errorf("skill %s: frontmatter key %q is not in the Agent Skills spec; host-specific keys break parity", dirName, key)
		}
		seen[key] = strings.TrimSpace(strings.TrimPrefix(line, key+":"))
	}
	if seen["name"] != dirName {
		return fmt.Errorf("skill %s: frontmatter name %q must equal the folder name", dirName, seen["name"])
	}
	if seen["description"] == "" {
		return fmt.Errorf("skill %s: description is required", dirName)
	}
	return nil
}

func readme(src Source) string {
	claude, agy, hooksNote := "`.claude-plugin/plugin.json`", "`.antigravity-plugin/plugin.json`", ""
	if len(src.Guards) > 0 {
		claude += " and `.claude-plugin/hooks.json`"
		agy += " and `hooks.json`"
		hooksNote = "\nHooks call the `gumbo` binary, which must be on your PATH.\n"
	}
	return fmt.Sprintf(`# %s plugin (generated)

Generated by `+"`gumbo pack`"+` from its source directory. Do not edit these files by hand.

One directory, installable in both hosts:

- **Claude Code** reads %s.
- **Antigravity** reads %s.
- Both read `+"`skills/`"+`.
%s
%s
`, src.Name, claude, agy, hooksNote, src.Description)
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	return buf.Bytes(), err
}

func lf(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }

// Write makes outDir match files exactly, removing generated files that no longer exist.
func Write(outDir string, files map[string][]byte) error {
	existing, err := list(outDir)
	if err != nil {
		return err
	}
	for _, p := range existing {
		if _, keep := files[p]; !keep {
			if err := os.Remove(filepath.Join(outDir, filepath.FromSlash(p))); err != nil {
				return err
			}
		}
	}
	for p, b := range files {
		full := filepath.Join(outDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Check reports every difference between outDir and files. Line endings are ignored
// so a Windows checkout with autocrlf doesn't count as drift.
func Check(outDir string, files map[string][]byte) ([]string, error) {
	existing, err := list(outDir)
	if err != nil {
		return nil, err
	}
	var drift []string
	onDisk := map[string]bool{}
	for _, p := range existing {
		onDisk[p] = true
		want, ok := files[p]
		if !ok {
			drift = append(drift, "extra:   "+p)
			continue
		}
		got, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(p)))
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(lf(got), lf(want)) {
			drift = append(drift, "changed: "+p)
		}
	}
	for p := range files {
		if !onDisk[p] {
			drift = append(drift, "missing: "+p)
		}
	}
	sort.Strings(drift)
	return drift, nil
}

func list(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == dir {
			return filepath.SkipAll
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out, err
}
