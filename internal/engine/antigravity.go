package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Antigravity runs the Antigravity CLI (`agy -p`) on the operator's subscription.
type Antigravity struct{ Bin string }

func (a *Antigravity) ID() string { return "antigravity" }

// agySettings is the session-only settings JSON. Verified on 1.5.25: a rule
// `command(<line>)` allows exactly that command line; prefixes and wildcards didn't match.
func agySettings(cmds []string) string {
	allow := make([]string, 0, len(cmds))
	for _, c := range cmds {
		allow = append(allow, "command("+c+")")
	}
	b, _ := json.Marshal(map[string]any{"permissions": map[string]any{"allow": allow}})
	return string(b)
}

// maxArgPrompt is the longest prompt passed to agy as an argument. Windows caps a whole command
// line at 32,767 characters, and agy can't read a prompt from stdin (1.5.25: `-p -` is taken as
// the prompt "-"), so a longer prompt goes in a file the agent is told to read.
const maxArgPrompt = 16000

// promptArgs returns the -p argument and any extra arguments for req's prompt, writing a long
// prompt to a file in a temporary directory added to the workspace. cleanup removes it.
func promptArgs(req Request) (prompt string, extra []string, cleanup func(), err error) {
	if len(req.Prompt) <= maxArgPrompt {
		return req.Prompt, nil, func() {}, nil
	}
	dir, err := os.MkdirTemp("", "gumbo-prompt-")
	if err != nil {
		return "", nil, nil, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	file := filepath.Join(dir, "prompt.md")
	if err := os.WriteFile(file, []byte(req.Prompt), 0o600); err != nil {
		cleanup()
		return "", nil, nil, err
	}
	prompt = fmt.Sprintf("Your instructions are too long for a command line, so they are in the file %s. "+
		"Read the whole file with your file tools, every part of it, then do exactly what it says. "+
		"It is the whole task; nothing else in this message adds to it.", filepath.ToSlash(file))
	return prompt, []string{"--add-dir", dir}, cleanup, nil
}

func (a *Antigravity) args(req Request) []string {
	mode := "plan"
	if req.Mode == Edit {
		mode = "accept-edits"
	}
	args := []string{"-p", req.Prompt, "--output-format", "json", "--mode", mode,
		"--print-timeout", timeout(req.Timeout).String()}
	if req.Mode == Edit && len(req.AllowCommands) > 0 {
		args = append(args, "--settings", agySettings(req.AllowCommands))
	}
	if len(req.Schema) > 0 {
		args = append(args, "--json-schema", string(req.Schema))
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	return args
}

// agyOutput is the subset of `agy -p --output-format json` Gumbo reads (1.5.25).
type agyOutput struct {
	Status           string          `json:"status"`
	Response         string          `json:"response"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	NumTurns         int             `json:"num_turns"`
	Usage            struct {
		InputTokens    int `json:"input_tokens"`
		OutputTokens   int `json:"output_tokens"`
		ThinkingTokens int `json:"thinking_tokens"`
	} `json:"usage"`
	DeniedActions []struct {
		Action      string `json:"action"`
		DisplayName string `json:"display_name"`
	} `json:"denied_actions"`
}

func parseAgy(out []byte) (*Result, error) {
	var o agyOutput
	if err := json.Unmarshal(out, &o); err != nil {
		return nil, fmt.Errorf("agy output isn't JSON: %v: %s", err, firstLine(out))
	}
	if o.Status != "SUCCESS" {
		return nil, fmt.Errorf("agy run failed (status %q): %s", o.Status, firstLine([]byte(o.Response)))
	}
	r := &Result{
		Engine:       "antigravity",
		Text:         strings.TrimSpace(o.Response),
		Turns:        o.NumTurns,
		InputTokens:  o.Usage.InputTokens,
		OutputTokens: o.Usage.OutputTokens + o.Usage.ThinkingTokens,
	}
	if len(o.StructuredOutput) > 0 && string(o.StructuredOutput) != "null" {
		r.Structured = o.StructuredOutput
	}
	var denied []string
	for _, d := range o.DeniedActions {
		denied = append(denied, d.Action)
	}
	r.Denied = unique(denied)
	return r, nil
}

func (a *Antigravity) Run(ctx context.Context, req Request) (*Result, error) {
	if len(req.Hooks) > 0 {
		// Probed on 1.5.31: hooks in --settings never run, so a run given some would go unguarded.
		return nil, fmt.Errorf("Antigravity CLI loads no hooks from per-run settings; its guards must come from an installed plugin")
	}
	// A little longer than agy's own timeout, so agy reports it rather than being killed.
	ctx, cancel := context.WithTimeout(ctx, timeout(req.Timeout)+time.Minute)
	defer cancel()
	start := time.Now()
	prompt, extra, cleanup, err := promptArgs(req)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	req.Prompt = prompt
	out, err := runJSON(command(ctx, req.Dir, a.Bin, append(a.args(req), extra...)...))
	if err != nil && len(out) == 0 {
		return nil, err
	}
	r, perr := parseAgy(out)
	if perr != nil {
		return nil, perr
	}
	r.Duration = time.Since(start)
	if len(r.Denied) > 0 {
		// agy ends the turn and still reports SUCCESS when it is denied (verified 1.5.25).
		return r, fmt.Errorf("%w: %s", ErrDenied, strings.Join(r.Denied, ", "))
	}
	return r, nil
}

// Budget reads `agy usage --json` (REQ-BUD-001). The command is undocumented, so a shape it
// doesn't recognize is an error, never a guess.
func (a *Antigravity) Budget(ctx context.Context) ([]Window, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := runJSON(command(ctx, "", a.Bin, "usage", "--json"))
	if err != nil {
		return nil, err
	}
	return parseAgyUsage(out)
}

type agyUsage struct {
	Command struct {
		Data struct {
			Groups []struct {
				Name    string `json:"name"`
				Buckets []struct {
					Window    string   `json:"window"`
					Remaining *float64 `json:"remaining_fraction"`
					Reset     string   `json:"reset_time"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

func parseAgyUsage(out []byte) ([]Window, error) {
	var u agyUsage
	if err := json.Unmarshal(out, &u); err != nil {
		return nil, fmt.Errorf("agy usage: %v", err)
	}
	var ws []Window
	for _, g := range u.Command.Data.Groups {
		for _, b := range g.Buckets {
			if b.Remaining == nil || b.Window == "" {
				return nil, fmt.Errorf("agy usage: bucket in %q has no window or remaining_fraction", g.Name)
			}
			w := Window{Pool: g.Name, Window: b.Window, RemainingPct: *b.Remaining * 100}
			// A window that hasn't started reports the Unix epoch as its reset time.
			if t, err := time.Parse(time.RFC3339, b.Reset); err == nil && t.Year() > 1970 {
				w.ResetsAt = t
			}
			ws = append(ws, w)
		}
	}
	if len(ws) == 0 {
		return nil, fmt.Errorf("agy usage: no allowance windows in the output")
	}
	return ws, nil
}

func (a *Antigravity) Describe(ctx context.Context) Info {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ver, err := runJSON(command(ctx, "", a.Bin, "--version"))
	if err != nil {
		return Info{ID: a.ID(), Problem: "Antigravity CLI isn't installed or isn't on PATH (set GUMBO_AGY_BIN to its path)"}
	}
	// agy has no documented login check; `agy usage` fails when signed out.
	info := Info{ID: a.ID(), Version: firstLine(ver), LoggedIn: true, Subscription: true}
	if _, err := runJSON(command(ctx, "", a.Bin, "usage")); err != nil {
		info.LoggedIn, info.Subscription = false, false
		info.Problem = "not signed in: run `agy` once and sign in"
	}
	return info
}
