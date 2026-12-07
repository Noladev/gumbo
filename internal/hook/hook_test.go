package hook

import (
	"bytes"
	"encoding/json"
	"testing"
)

// Payloads shaped like each host's documented PreToolUse input.
const (
	claudeShell = `{"session_id":"s1","transcript_path":"/t","cwd":"/repo","hook_event_name":"PreToolUse",
		"tool_name":"Bash","tool_input":{"command":"git commit -m wip --no-verify","description":"commit"}}`
	claudeSafe = `{"session_id":"s1","cwd":"/repo","hook_event_name":"PreToolUse",
		"tool_name":"Bash","tool_input":{"command":"git commit -m wip"}}`
	claudeEdit = `{"session_id":"s1","cwd":"/repo","hook_event_name":"PreToolUse",
		"tool_name":"Edit","tool_input":{"file_path":"/repo/a.go","old_string":"a","new_string":"b"}}`
	agyShell = `{"conversationId":"c1","workspacePaths":["/repo"],"hookEventName":"PreToolUse","cwd":"/repo",
		"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git push --no-verify","WaitMsBeforeAsync":0}},"stepIdx":3}`
	agySafe = `{"conversationId":"c1","hookEventName":"PreToolUse","cwd":"/repo",
		"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"echo --no-verify-docs"}}}`
	agyEdit = `{"conversationId":"c1","hookEventName":"PreToolUse","cwd":"/repo",
		"toolCall":{"id":"t2","name":"edit_file","args":{"Path":"/repo/a.go","Target":"a","Replacement":"b"}}}`
)

func TestDetect(t *testing.T) {
	for payload, want := range map[string]Host{claudeShell: ClaudeCode, agyShell: Antigravity} {
		got, err := Detect([]byte(payload))
		if err != nil || got != want {
			t.Fatalf("Detect = %q, %v; want %q", got, err, want)
		}
	}
	if _, err := Detect([]byte(`{"foo":1}`)); err == nil {
		t.Fatal("ambiguous payload should not be detected")
	}
}

func TestParseNormalizes(t *testing.T) {
	cases := []struct {
		payload string
		kind    Kind
		command string
		path    string
	}{
		{claudeShell, Shell, "git commit -m wip --no-verify", ""},
		{claudeEdit, Edit, "", "/repo/a.go"},
		{agyShell, Shell, "git push --no-verify", ""},
		{agyEdit, Edit, "", "/repo/a.go"},
	}
	for _, c := range cases {
		ev, err := Parse([]byte(c.payload), "")
		if err != nil {
			t.Fatal(err)
		}
		if ev.Name != "PreToolUse" || ev.Kind != c.kind || ev.Command != c.command || ev.Path != c.path {
			t.Fatalf("got %+v", ev)
		}
	}
}

func TestNoVerifyGuard(t *testing.T) {
	g, ok := Lookup("no-verify")
	if !ok {
		t.Fatal("no-verify guard not registered")
	}
	for payload, deny := range map[string]bool{claudeShell: true, claudePowerShell: true, claudeSafe: false, agyShell: true, agySafe: false, agyEdit: false} {
		ev, _ := Parse([]byte(payload), "")
		if got := g.Check(ev).Deny; got != deny {
			t.Fatalf("%s: deny = %v, want %v", ev.Command, got, deny)
		}
	}
}

func TestRespondDialects(t *testing.T) {
	deny := Decision{Deny: true, Reason: "nope"}

	// Claude Code: deny via hookSpecificOutput; no objection prints nothing.
	ev, _ := Parse([]byte(claudeShell), "")
	var out bytes.Buffer
	if err := Respond(&out, ev, deny); err != nil {
		t.Fatal(err)
	}
	var c map[string]map[string]string
	if err := json.Unmarshal(out.Bytes(), &c); err != nil || c["hookSpecificOutput"]["permissionDecision"] != "deny" ||
		c["hookSpecificOutput"]["permissionDecisionReason"] != "nope" {
		t.Fatalf("claude deny output: %s", out.String())
	}
	out.Reset()
	Respond(&out, ev, Decision{})
	if out.Len() != 0 {
		t.Fatalf("claude no-objection must print nothing, got %q", out.String())
	}

	// Antigravity: deny via decision/reason; no objection is "ask" (never {} or "allow").
	ev, _ = Parse([]byte(agyShell), "")
	out.Reset()
	Respond(&out, ev, deny)
	var a map[string]string
	if err := json.Unmarshal(out.Bytes(), &a); err != nil || a["decision"] != "deny" || a["reason"] != "nope" {
		t.Fatalf("antigravity deny output: %s", out.String())
	}
	out.Reset()
	Respond(&out, ev, Decision{})
	if got := bytes.TrimSpace(out.Bytes()); string(got) != `{"decision":"ask"}` {
		t.Fatalf("antigravity no-objection must defer with ask, got %q", got)
	}
}

func TestDenyOnlyForPreToolUse(t *testing.T) {
	ev := &Event{Host: Antigravity, Name: "Stop"}
	if err := Respond(&bytes.Buffer{}, ev, Decision{Deny: true}); err == nil {
		t.Fatal("deny on Stop should be rejected")
	}
}

// Claude Code on Windows runs shell commands through its PowerShell tool.
const claudePowerShell = `{"session_id":"s","cwd":"C:\r","hook_event_name":"PreToolUse","tool_name":"PowerShell","tool_input":{"command":"git commit --no-verify -m x"}}`
