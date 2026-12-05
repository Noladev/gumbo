package engine

import (
	"context"
	"encoding/json"
	"fmt"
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
	// A little longer than agy's own timeout, so agy reports it rather than being killed.
	ctx, cancel := context.WithTimeout(ctx, timeout(req.Timeout)+time.Minute)
	defer cancel()
	start := time.Now()
	out, err := runJSON(command(ctx, req.Dir, a.Bin, a.args(req)...))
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
