package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Claude runs Claude Code (`claude -p`) on the operator's subscription.
type Claude struct{ Bin string }

func (c *Claude) ID() string { return "claude-code" }

// Tools Claude Code may use in each mode. Anything else is denied in headless mode.
var claudeReadTools = []string{"Read", "Grep", "Glob"}
var claudeEditTools = []string{"Read", "Grep", "Glob", "Write", "Edit"}

func (c *Claude) args(req Request) []string {
	// The prompt goes on stdin (see Run), so its size and newlines never meet a command line.
	args := []string{"-p", "--output-format", "json"}
	tools := claudeReadTools
	if req.Mode == Edit {
		tools = claudeEditTools
		for _, cmd := range req.AllowCommands {
			tools = append(tools, "Bash("+cmd+")", "PowerShell("+cmd+")") // PowerShell: the shell tool on Windows
		}
	}
	args = append(args, "--allowedTools", strings.Join(tools, ","))
	if req.Mode == ReadOnly {
		args = append(args, "--disallowedTools", "Bash,PowerShell,Write,Edit,NotebookEdit")
	}
	if len(req.Schema) > 0 {
		args = append(args, "--json-schema", string(req.Schema))
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	return args
}

// claudeOutput is the subset of `claude -p --output-format json` Gumbo reads (2.1.337).
type claudeOutput struct {
	Type              string          `json:"type"`
	Subtype           string          `json:"subtype"`
	IsError           bool            `json:"is_error"`
	Result            string          `json:"result"`
	StructuredOutput  json.RawMessage `json:"structured_output"`
	NumTurns          int             `json:"num_turns"`
	PermissionDenials []struct {
		ToolName string `json:"tool_name"`
	} `json:"permission_denials"`
	Usage struct {
		InputTokens              int `json:"input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		OutputTokens             int `json:"output_tokens"`
	} `json:"usage"`
	ModelUsage map[string]json.RawMessage `json:"modelUsage"`
}

func parseClaude(out []byte) (*Result, error) {
	var o claudeOutput
	if err := json.Unmarshal(out, &o); err != nil {
		return nil, fmt.Errorf("claude output isn't JSON: %v: %s", err, firstLine(out))
	}
	if o.IsError || (o.Subtype != "" && o.Subtype != "success") {
		return nil, fmt.Errorf("claude run failed (%s): %s", o.Subtype, firstLine([]byte(o.Result)))
	}
	r := &Result{
		Engine:       "claude-code",
		Text:         o.Result,
		Turns:        o.NumTurns,
		InputTokens:  o.Usage.InputTokens + o.Usage.CacheCreationInputTokens + o.Usage.CacheReadInputTokens,
		OutputTokens: o.Usage.OutputTokens,
	}
	if len(o.StructuredOutput) > 0 && string(o.StructuredOutput) != "null" {
		r.Structured = o.StructuredOutput
	}
	for m := range o.ModelUsage {
		r.Model = m // one model in a plain run; the last one wins otherwise
	}
	var denied []string
	for _, d := range o.PermissionDenials {
		denied = append(denied, d.ToolName)
	}
	r.Denied = unique(denied)
	return r, nil
}

func (c *Claude) Run(ctx context.Context, req Request) (*Result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout(req.Timeout))
	defer cancel()
	start := time.Now()
	cmd := command(ctx, req.Dir, c.Bin, c.args(req)...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	out, err := runJSON(cmd)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	r, perr := parseClaude(out)
	if perr != nil {
		return nil, perr
	}
	r.Duration = time.Since(start)
	if len(r.Denied) > 0 {
		return r, fmt.Errorf("%w: %s", ErrDenied, strings.Join(r.Denied, ", "))
	}
	return r, nil
}

// claudeAuth is the subset of `claude auth status` Gumbo reads. It never reads or keeps the
// account's email or organization.
type claudeAuth struct {
	LoggedIn       bool   `json:"loggedIn"`
	AuthMethod     string `json:"authMethod"`
	LoginExpiresAt string `json:"loginExpiresAt"`
}

func parseClaudeAuth(out []byte, now time.Time) Info {
	info := Info{ID: "claude-code"}
	var a claudeAuth
	if err := json.Unmarshal(out, &a); err != nil {
		info.Problem = "couldn't read `claude auth status`; run `claude auth login`"
		return info
	}
	info.LoggedIn = a.LoggedIn
	info.Subscription = a.AuthMethod == "claude.ai"
	if t, err := time.Parse(time.RFC3339, a.LoginExpiresAt); err == nil {
		info.LoginExpiresAt = t
	}
	switch {
	case !a.LoggedIn:
		info.Problem = "not logged in: run `claude auth login`"
	case !info.Subscription:
		info.Problem = fmt.Sprintf("logged in with %q, not a claude.ai subscription; Gumbo runs on subscriptions only", a.AuthMethod)
	case !info.LoginExpiresAt.IsZero() && info.LoginExpiresAt.Before(now):
		info.Problem = "login expired: run `claude auth login`"
	}
	return info
}

// Budget is what Claude Code's status line last saw (see StatusLine), or unknown when
// `gumbo statusline` has never run as its status line.
func (c *Claude) Budget(context.Context) ([]Window, error) { return claudeBudget(time.Now()) }

func (c *Claude) Describe(ctx context.Context) Info {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ver, err := runJSON(command(ctx, "", c.Bin, "--version"))
	if err != nil {
		return Info{ID: c.ID(), Problem: "Claude Code isn't installed or isn't on PATH (set GUMBO_CLAUDE_BIN to its path)"}
	}
	out, _ := runJSON(command(ctx, "", c.Bin, "auth", "status"))
	info := parseClaudeAuth(out, time.Now())
	info.Version = strings.TrimSuffix(firstLine(ver), " (Claude Code)")
	return info
}
