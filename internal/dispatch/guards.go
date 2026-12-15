package dispatch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/hook"
)

// PluginName is the Gumbo plugin's name, as an engine lists it.
const PluginName = "gumbo"

// guardTimeout is each guard's time limit in seconds, as the plugin gives it.
const guardTimeout = 10

// Where the author's guards came from (REQ-GRD-005).
const (
	FromSettings = "per-run settings"
	FromPlugin   = "the Gumbo plugin"
)

// beforeToolGuards lists the before-tool guards Gumbo ships, in a stable order.
func beforeToolGuards() []hook.Guard {
	var out []hook.Guard
	for _, n := range hook.Names() {
		if g, _ := hook.Lookup(n); g.Event == "PreToolUse" && g.Check != nil {
			out = append(out, g)
		}
	}
	return out
}

// authorGuards decides, before the author runs, how Gumbo's guards reach it
// (SPEC-gumbo-dispatch-guards): an engine older than its guards were probed on is refused
// (REQ-GRD-004); one that loads no hooks from per-run settings must have the Gumbo plugin
// enabled (REQ-GRD-002); any other gets the guards in its per-run settings, run from the
// gumbo executable by full path (REQ-GRD-001). why is a refusal, or "".
func authorGuards(ctx context.Context, c Config, r *Result) (hooks []engine.Hook, why string) {
	id := c.Author.ID()
	if p := engine.VersionProblem(id, c.Author.Describe(ctx).Version); p != "" {
		return nil, p
	}
	tools := hook.Tools[hook.Host(id)]
	if tools == nil {
		return nil, "" // no hook dialect for this engine, so no guards to give it
	}
	guards := beforeToolGuards()
	if pe, ok := c.Author.(engine.PluginHooks); ok {
		on, err := pe.PluginEnabled(ctx, PluginName)
		if err != nil || !on {
			reason := "it isn't enabled"
			if err != nil {
				reason = "its plugin list couldn't be read: " + err.Error()
			}
			return nil, fmt.Sprintf("the Gumbo plugin must be installed and enabled in Antigravity, because a dispatch with %s as the author gets Gumbo's guards only from it, and %s", id, reason)
		}
		for _, g := range guards {
			r.Guards = append(r.Guards, g.Name)
		}
		r.GuardSource = FromPlugin
		return nil, ""
	}
	exe := c.Gumbo
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return nil, "couldn't find the running gumbo executable for the author's guards: " + err.Error()
		}
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	for _, g := range guards {
		var names []string
		for _, k := range g.Kinds {
			names = append(names, tools[k]...)
		}
		if len(names) == 0 {
			continue
		}
		hooks = append(hooks, engine.Hook{
			Event: g.Event, Tools: names, Command: exe,
			Args: []string{"hook", g.Name, "--host", id}, Timeout: guardTimeout,
		})
		r.Guards = append(r.Guards, g.Name)
	}
	if len(hooks) > 0 {
		r.GuardSource = FromSettings
	}
	return hooks, ""
}

// guardsLine is the evidence's line on the author's guards (REQ-GRD-005).
func guardsLine(r *Result) string {
	if len(r.Guards) == 0 {
		return "- Guards for the author: none\n"
	}
	return fmt.Sprintf("- Guards for the author: `%s`, from %s\n", strings.Join(r.Guards, "`, `"), r.GuardSource)
}
