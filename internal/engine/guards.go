package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Hook is a command an engine runs before matching tool calls during one run, given in that
// run's own settings (SPEC-gumbo-dispatch-guards). It runs without a shell: Command is an
// executable's full path and Args its arguments.
type Hook struct {
	Event   string   // e.g. PreToolUse
	Tools   []string // the engine's own names of the tools it matches
	Command string
	Args    []string
	Timeout int // seconds; 0 leaves the engine's default
}

// PluginHooks is an engine that loads no hooks from per-run settings, so a run's guards can only
// come from a plugin the person installed and enabled (REQ-GRD-002).
type PluginHooks interface {
	PluginEnabled(ctx context.Context, name string) (bool, error)
}

// GuardsProbedOn is, for each engine, the version its hook answers were last probed on
// (docs/ENGINES.md). Older versions are refused rather than trusted (REQ-GRD-004).
var GuardsProbedOn = map[string]string{
	"claude-code": "2.1.337",
	"antigravity": "1.5.31",
}

var versionNumber = regexp.MustCompile(`\d+(\.\d+)+`)

// VersionProblem says why an engine's reported version can't be trusted with Gumbo's guards, or
// "" when it can, or when Gumbo has probed no version of the engine.
func VersionProblem(id, reported string) string {
	need, ok := GuardsProbedOn[id]
	if !ok {
		return ""
	}
	found := versionNumber.FindString(reported)
	if found == "" {
		return fmt.Sprintf("couldn't read %s's version; Gumbo's guards need %s or later", id, need)
	}
	if compareVersions(found, need) < 0 {
		return fmt.Sprintf("%s is version %s; Gumbo's guards were probed on %s and need it or later", id, found, need)
	}
	return ""
}

// compareVersions compares dotted numbers: -1, 0 or 1. Missing parts count as 0.
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
	}
	return 0
}

// claudeHookSettings is the per-run settings JSON for Claude Code's --settings: one matcher
// group per hook, each running its command by path with args (no shell), and blocking the call
// when the hook can't run (onFailure: block, probed on 2.1.337).
func claudeHookSettings(hooks []Hook) string {
	type handler struct {
		Type      string   `json:"type"`
		Command   string   `json:"command"`
		Args      []string `json:"args"`
		OnFailure string   `json:"onFailure"`
		Timeout   int      `json:"timeout,omitempty"`
	}
	type group struct {
		Matcher string    `json:"matcher"`
		Hooks   []handler `json:"hooks"`
	}
	events := map[string][]group{}
	for _, h := range hooks {
		args := h.Args
		if args == nil {
			args = []string{}
		}
		events[h.Event] = append(events[h.Event], group{
			Matcher: strings.Join(h.Tools, "|"),
			Hooks:   []handler{{Type: "command", Command: h.Command, Args: args, OnFailure: "block", Timeout: h.Timeout}},
		})
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(map[string]any{"hooks": events})
	return strings.TrimSpace(b.String())
}

// PluginEnabled reads `agy plugin list` and reports whether the named plugin is installed and
// enabled. A list it can't read, or one that doesn't say, is an error, never a guess.
func (a *Antigravity) PluginEnabled(ctx context.Context, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := runJSON(command(ctx, "", a.Bin, "plugin", "list"))
	if err != nil {
		return false, err
	}
	return parsePluginList(out, name)
}

// parsePluginList finds a plugin in `agy plugin list` output and whether it is enabled. It takes
// JSON (a list of plugins, or an object holding one under "plugins") or text, where the plugin's
// name is a word on a line and "enabled" or "disabled" is on that line or the indented lines
// under it.
func parsePluginList(out []byte, name string) (bool, error) {
	var list []map[string]any
	if json.Unmarshal(out, &list) != nil {
		var wrapped struct {
			Plugins []map[string]any `json:"plugins"`
		}
		if json.Unmarshal(out, &wrapped) == nil {
			list = wrapped.Plugins
		}
	}
	if list != nil {
		for _, p := range list {
			if n, _ := p["name"].(string); !pluginNamed(n, name) {
				continue
			}
			if e, ok := p["enabled"].(bool); ok {
				return e, nil
			}
			if s, ok := p["status"].(string); ok {
				if on, known := enabledWord(s); known {
					return on, nil
				}
			}
			return false, fmt.Errorf("agy plugin list doesn't say whether %s is enabled", name)
		}
		return false, nil
	}

	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	for i, line := range lines {
		named := false
		for _, w := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t:,;()[]|*'\"`", r) }) {
			if pluginNamed(w, name) {
				named = true
				break
			}
		}
		if !named {
			continue
		}
		block := []string{line}
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == "" || (next[0] != ' ' && next[0] != '\t') {
				break
			}
			block = append(block, next)
		}
		for _, l := range block {
			if on, known := enabledWord(l); known {
				return on, nil
			}
		}
		return false, fmt.Errorf("agy plugin list doesn't say whether %s is enabled", name)
	}
	return false, nil // not installed
}

// pluginNamed matches a plugin's name as agy may print it: alone, or with @source after it.
func pluginNamed(word, name string) bool {
	word = strings.ToLower(strings.TrimSpace(word))
	before, _, _ := strings.Cut(word, "@")
	return before == strings.ToLower(name)
}

// enabledWord reads "enabled" or "disabled" in s; known is false when it says neither.
func enabledWord(s string) (on, known bool) {
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !('a' <= r && r <= 'z') }) {
		switch w {
		case "disabled":
			return false, true
		case "enabled":
			return true, true
		}
	}
	return false, false
}
