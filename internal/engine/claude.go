package engine

import (
	"bytes"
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
	// stream-json (which -p only allows with --verbose) carries the allowance windows Claude
	// Code reports during the run, which plain json drops (SPEC-gumbo-ledger-dispatch).
	args := []string{"-p", "--output-format", "stream-json", "--verbose"}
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
	if len(req.Hooks) > 0 {
		args = append(args, "--settings", claudeHookSettings(req.Hooks)) // REQ-GRD-001
	}
	if len(req.Schema) > 0 {
		args = append(args, "--json-schema", string(req.Schema))
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	return args
}

// claudeOutput is the subset of Claude Code's result Gumbo reads (2.1.337): the whole output
// of `claude -p --output-format json`, and the last event of `--output-format stream-json`.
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

// claudeStream reads `claude -p --output-format stream-json --verbose` line by line as Claude
// Code writes it: one JSON event per line, ending with a "result" event shaped like the json
// output. It keeps that result, and the last report of each allowance window with the time it
// was seen.
type claudeStream struct {
	now     func() time.Time
	partial []byte
	first   []byte // the first line, for error messages
	result  []byte
	windows map[string]savedWindow
}

func (s *claudeStream) Write(p []byte) (int, error) {
	s.partial = append(s.partial, p...)
	for {
		i := bytes.IndexByte(s.partial, '\n')
		if i < 0 {
			return len(p), nil
		}
		s.line(s.partial[:i])
		s.partial = s.partial[i+1:]
	}
}

// close reads a last line that has no newline after it.
func (s *claudeStream) close() {
	if len(s.partial) > 0 {
		s.line(s.partial)
		s.partial = nil
	}
}

func (s *claudeStream) line(b []byte) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return
	}
	if s.first == nil {
		s.first = append([]byte{}, b...)
	}
	var ev struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(b, &ev) != nil {
		return
	}
	switch ev.Type {
	case "result":
		s.result = append([]byte{}, b...)
	case "rate_limit_event":
		for _, w := range parseRateLimitEvent(b, s.now()) {
			if s.windows == nil {
				s.windows = map[string]savedWindow{}
			}
			s.windows[w.Window] = w // a later report of a window replaces an earlier one
		}
	}
}

// parseClaudeStream reads a whole stream-json output; Run reads it as it comes instead.
func parseClaudeStream(out []byte, now time.Time) (*Result, map[string]savedWindow, error) {
	s := &claudeStream{now: func() time.Time { return now }}
	s.Write(out)
	s.close()
	r, err := s.parse()
	return r, s.windows, err
}

func (s *claudeStream) parse() (*Result, error) {
	if s.result == nil {
		return nil, fmt.Errorf("claude output has no result event: %s", firstLine(s.first))
	}
	return parseClaude(s.result)
}

func (c *Claude) Run(ctx context.Context, req Request) (*Result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout(req.Timeout))
	defer cancel()
	start := time.Now()
	cmd := command(ctx, req.Dir, c.Bin, c.args(req)...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	stream := &claudeStream{now: time.Now}
	cmd.Stdout = stream
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	stream.close()
	if len(stream.windows) > 0 {
		// A run that fails still spent allowance. A save failure doesn't cost the run its
		// result: the snapshot is only ever a best reading.
		_ = saveWindows(stream.windows, time.Now())
	}
	// A run that ends before its result event (a timeout, a crash) keeps its command error and
	// stderr; a stream with only an init line in it says nothing about why the run stopped.
	if err != nil && stream.result == nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 2000 {
			msg = msg[:2000] + "…"
		}
		return nil, fmt.Errorf("%s: %w: %s", cmd.Path, err, msg)
	}
	r, perr := stream.parse()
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

// Budget is what Claude Code last reported, to its status line (see StatusLine) or during a
// headless run (see Run), or unknown when neither has saved a snapshot.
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
