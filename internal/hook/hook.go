// Package hook translates between each host's hook dialect and one neutral event,
// so a guardrail is written once and behaves the same in every supported host.
//
// Dialects (as of Claude Code 2.1.x and Antigravity CLI 1.5.x):
//
//   - Claude Code: snake_case payload (tool_name, tool_input); a PreToolUse denial is
//     hookSpecificOutput.permissionDecision = "deny"; no objection = print nothing.
//   - Antigravity: camelCase payload (toolCall.name, toolCall.args); a PreToolUse denial
//     is {"decision":"deny","reason":...}; no objection = {"decision":"ask"}, which hands
//     the call to the user's normal permission flow. Verified on CLI 1.5.24: {} is treated
//     as a denial, and "allow" auto-approves the call, bypassing the user's permissions.
//
// After a tool (PostToolUse), verified on Claude Code 2.1.337 and Antigravity CLI 1.5.25:
// Claude Code shows {"decision":"block","reason":...} to the model; Antigravity parses output
// as strict protojson and shows {"overwriteResult":...} in place of the tool's result.
package hook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Host identifies a hook dialect.
type Host string

const (
	ClaudeCode  Host = "claude-code"
	Antigravity Host = "antigravity"
)

// Kind is a host-neutral category of tool.
type Kind string

const (
	Shell Kind = "shell"
	Read  Kind = "read"
	Write Kind = "write"
	Edit  Kind = "edit"
	Other Kind = "other"
)

// Tools maps each neutral kind to the tool names each host uses. It is the single source
// for hook matchers, so generated plugins and the adapter can't disagree.
var Tools = map[Host]map[Kind][]string{
	ClaudeCode: {
		Shell: {"Bash", "PowerShell"}, // PowerShell: Claude Code's shell tool on Windows
		Read:  {"Read", "Grep", "Glob"},
		Write: {"Write"},
		Edit:  {"Edit", "MultiEdit", "NotebookEdit"},
	},
	Antigravity: {
		Shell: {"run_command"},
		Read:  {"read_file", "view_file"},
		Write: {"write_file"},
		Edit:  {"edit_file"},
	},
}

// Event is the neutral form of a hook invocation.
type Event struct {
	Host    Host
	Name    string // PreToolUse, PostToolUse, Stop, ...
	Tool    string // the host's raw tool name
	Kind    Kind
	Command string // shell command line, for Kind == Shell
	Path    string // target file, for read/write/edit tools
	CWD     string
	Session string
	Result  string // the tool's result, as Antigravity passes it to PostToolUse hooks
}

// Decision is a guard's answer. The zero value means "no objection" (before a tool)
// or "nothing to report" (after it).
type Decision struct {
	Deny   bool
	Reason string
	Report string // after-tool only: text the agent should see
}

type claudePayload struct {
	SessionID string         `json:"session_id"`
	CWD       string         `json:"cwd"`
	Event     string         `json:"hook_event_name"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

type agyPayload struct {
	ConversationID string `json:"conversationId"`
	CWD            string `json:"cwd"`
	Event          string `json:"hookEventName"`
	Result         string `json:"result"`
	ToolCall       *struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

// Detect guesses the dialect from the payload's shape.
func Detect(data []byte) (Host, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return "", fmt.Errorf("hook payload is not a JSON object: %w", err)
	}
	_, claude := probe["hook_event_name"]
	_, agy := probe["hookEventName"]
	switch {
	case claude && !agy:
		return ClaudeCode, nil
	case agy && !claude:
		return Antigravity, nil
	}
	return "", errors.New("can't tell which host sent this hook payload; pass --host")
}

// Parse reads a payload in the given dialect. An empty host means detect it.
func Parse(data []byte, host Host) (*Event, error) {
	if host == "" {
		h, err := Detect(data)
		if err != nil {
			return nil, err
		}
		host = h
	}
	switch host {
	case ClaudeCode:
		var p claudePayload
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("claude-code hook payload: %w", err)
		}
		ev := &Event{Host: host, Name: p.Event, Tool: p.ToolName, CWD: p.CWD, Session: p.SessionID}
		ev.Kind = kindOf(host, p.ToolName)
		ev.Command = str(p.ToolInput, "command")
		ev.Path = first(str(p.ToolInput, "file_path"), str(p.ToolInput, "notebook_path"), str(p.ToolInput, "path"))
		return ev, nil
	case Antigravity:
		var p agyPayload
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("antigravity hook payload: %w", err)
		}
		ev := &Event{Host: host, Name: p.Event, CWD: p.CWD, Session: p.ConversationID, Result: p.Result}
		if p.ToolCall != nil {
			ev.Tool = p.ToolCall.Name
			ev.Kind = kindOf(host, p.ToolCall.Name)
			ev.Command = str(p.ToolCall.Args, "CommandLine")
			ev.Path = str(p.ToolCall.Args, "Path")
		}
		return ev, nil
	}
	return nil, fmt.Errorf("unknown host %q (want %s or %s)", host, ClaudeCode, Antigravity)
}

// Respond writes the decision in the event's dialect.
func Respond(w io.Writer, ev *Event, d Decision) error {
	if d.Deny && ev.Name != "PreToolUse" {
		return fmt.Errorf("deny is only supported for PreToolUse, not %s", ev.Name)
	}
	if d.Report != "" && ev.Name != "PostToolUse" {
		return fmt.Errorf("a report is only supported for PostToolUse, not %s", ev.Name)
	}
	var out any
	switch {
	case ev.Name == "PostToolUse" && ev.Host == ClaudeCode:
		if d.Report == "" {
			return nil
		}
		// Verified on 2.1.337: the reason reaches the model; the tool's result stands.
		out = map[string]any{"decision": "block", "reason": d.Report}
	case ev.Name == "PostToolUse" && ev.Host == Antigravity:
		// Verified on CLI 1.5.25: hook output is strict protojson (an unknown field voids
		// it), and overwriteResult replaces what the model sees as the tool's result.
		if d.Report == "" {
			out = map[string]any{}
		} else if ev.Result == "" {
			out = map[string]any{"overwriteResult": d.Report}
		} else {
			out = map[string]any{"overwriteResult": ev.Result + "\n\n" + d.Report}
		}
	case ev.Host == ClaudeCode:
		if !d.Deny {
			return nil // no output: Claude Code applies the user's normal permissions
		}
		out = map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "deny",
			"permissionDecisionReason": d.Reason,
		}}
	case ev.Host == Antigravity:
		if !d.Deny {
			// "ask" defers to the user's permissions. Not {} (denies) or "allow" (bypasses).
			out = map[string]any{"decision": "ask"}
		} else {
			out = map[string]any{"decision": "deny", "reason": d.Reason}
		}
	default:
		return fmt.Errorf("unknown host %q", ev.Host)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func kindOf(host Host, tool string) Kind {
	for kind, names := range Tools[host] {
		for _, n := range names {
			if n == tool {
				return kind
			}
		}
	}
	return Other
}

func str(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
