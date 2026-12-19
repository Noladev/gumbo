package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanEnvRemovesKeysAndHostVariables(t *testing.T) {
	in := []string{
		"PATH=/bin", "HOME=/h",
		"ANTHROPIC_API_KEY=sk-x", "ANTHROPIC_BASE_URL=http://host", "anthropic_api_key=lower",
		"CLAUDECODE=1", "CLAUDE_CODE_SIMPLE=1", "CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH=1", "CLAUDE_PID=9",
		"GEMINI_API_KEY=g", "OPENAI_API_KEY=o",
		"CLAUDE_CODE_OAUTH_TOKEN=keep-me", "CLAUDE_CONFIG_DIR=/c",
	}
	got := strings.Join(CleanEnv(in), " ")
	for _, want := range []string{"PATH=/bin", "HOME=/h", "CLAUDE_CODE_OAUTH_TOKEN=keep-me", "CLAUDE_CONFIG_DIR=/c"} {
		if !strings.Contains(got, want) {
			t.Errorf("CleanEnv dropped %s: %s", want, got)
		}
	}
	for _, gone := range []string{"sk-x", "http://host", "lower", "CLAUDECODE", "CLAUDE_CODE_SIMPLE", "HOST_AUTH", "CLAUDE_PID", "GEMINI", "OPENAI"} {
		if strings.Contains(got, gone) {
			t.Errorf("CleanEnv kept %s: %s", gone, got)
		}
	}
}

// Trimmed from a real `claude -p --output-format json --json-schema ...` run (2.1.337).
const claudeOK = `{"type":"result","subtype":"success","is_error":false,"num_turns":2,
"result":"{\"decision\":\"approve\",\"reasons\":[\"ok\"]}",
"structured_output":{"decision":"approve","reasons":["ok"]},
"permission_denials":[],
"usage":{"input_tokens":2,"cache_creation_input_tokens":300,"cache_read_input_tokens":10,"output_tokens":100},
"modelUsage":{"claude-opus-5-5":{"inputTokens":2}}}`

func TestParseClaude(t *testing.T) {
	r, err := parseClaude([]byte(claudeOK))
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Structured) != `{"decision":"approve","reasons":["ok"]}` || r.Turns != 2 || r.InputTokens != 312 ||
		r.OutputTokens != 100 || r.Model != "claude-opus-5-5" || len(r.Denied) != 0 {
		t.Fatalf("got %+v", r)
	}

	denied := strings.Replace(claudeOK, `"permission_denials":[]`, `"permission_denials":[{"tool_name":"Bash"},{"tool_name":"Bash"}]`, 1)
	r, _ = parseClaude([]byte(denied))
	if len(r.Denied) != 1 || r.Denied[0] != "Bash" {
		t.Fatalf("denials: %v", r.Denied)
	}

	failed := strings.Replace(claudeOK, `"is_error":false`, `"is_error":true`, 1)
	if _, err := parseClaude([]byte(failed)); err == nil {
		t.Fatal("an is_error result parsed as success")
	}
	if _, err := parseClaude([]byte("not json")); err == nil {
		t.Fatal("garbage parsed as success")
	}
}

// Trimmed from a real `agy -p --output-format json` run (1.5.25) that was denied a command.
const agyDenied = `{"conversation_id":"x","status":"SUCCESS","response":"","num_turns":1,
"usage":{"input_tokens":1000,"output_tokens":300,"thinking_tokens":200},
"denied_actions":[{"action":"command","display_name":"Bash"}]}`

func TestParseAgy(t *testing.T) {
	r, err := parseAgy([]byte(agyDenied))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Denied) != 1 || r.Denied[0] != "command" || r.OutputTokens != 500 {
		t.Fatalf("got %+v", r)
	}
	ok := `{"status":"SUCCESS","response":"{\"decision\":\"veto\"}\n","structured_output":{"decision":"veto"},"num_turns":1}`
	r, err = parseAgy([]byte(ok))
	if err != nil || string(r.Structured) != `{"decision":"veto"}` || r.Text != `{"decision":"veto"}` {
		t.Fatalf("got %+v, %v", r, err)
	}
	if _, err := parseAgy([]byte(`{"status":"ERROR","response":"boom"}`)); err == nil {
		t.Fatal("an ERROR status parsed as success")
	}
}

// The shape of `agy usage --json` (1.5.x), with made-up numbers.
const agyUsageJSON = `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
{"name":"Gemini Models","buckets":[
 {"id":"gemini-weekly","window":"weekly","remaining_fraction":0.9,"reset_time":"2026-12-14T16:00:00Z"},
 {"id":"gemini-5h","window":"5h","remaining_fraction":0.4,"reset_time":"2026-12-07T21:00:00Z"}]},
{"name":"Claude and GPT models","buckets":[
 {"id":"3p-5h","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}`

// SPEC-gumbo-ledger SCN-001. Covers REQ-BUD-001, REQ-BUD-002.
func TestParseAgyUsage(t *testing.T) {
	ws, err := parseAgyUsage([]byte(agyUsageJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 3 || ws[1].Pool != "Gemini Models" || ws[1].Window != "5h" || ws[1].RemainingPct != 40 || ws[1].ResetsAt.IsZero() {
		t.Fatalf("got %+v", ws)
	}
	if !ws[2].ResetsAt.IsZero() {
		t.Fatal("a window that hasn't started should have no reset time")
	}
	for _, bad := range []string{`{}`, `not json`, `{"command":{"data":{"groups":[{"name":"x","buckets":[{"window":"5h"}]}]}}}`} {
		if _, err := parseAgyUsage([]byte(bad)); err == nil {
			t.Fatalf("%s parsed without error", bad)
		}
	}
	t.Setenv("GUMBO_HOME", t.TempDir())
	if ws, err := (&Claude{}).Budget(context.Background()); ws != nil || err != nil {
		t.Fatalf("with no status line snapshot, Claude Code's budget should be unknown (nil, nil), got %v, %v", ws, err)
	}
}

func TestParseClaudeAuth(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		json, problem string
		sub           bool
	}{
		{`{"loggedIn":true,"authMethod":"claude.ai","loginExpiresAt":"2027-01-03T15:55:47.758Z"}`, "", true},
		{`{"loggedIn":true,"authMethod":"claude.ai","loginExpiresAt":"2026-11-01T00:00:00Z"}`, "login expired", true},
		{`{"loggedIn":true,"authMethod":"apiKey"}`, "subscriptions only", false},
		{`{"loggedIn":false}`, "not logged in", false},
		{`garbage`, "claude auth login", false},
	}
	for _, c := range cases {
		info := parseClaudeAuth([]byte(c.json), now)
		if c.problem == "" && info.Problem != "" || !strings.Contains(info.Problem, c.problem) || info.Subscription != c.sub {
			t.Errorf("%s: got %+v", c.json, info)
		}
	}
}

func TestArgs(t *testing.T) {
	c := (&Claude{}).args(Request{Prompt: "p", Mode: Edit, AllowCommands: []string{"roux check"}, Schema: []byte(`{}`)})
	got := strings.Join(c, " ")
	if !strings.Contains(got, "Bash(roux check)") || !strings.Contains(got, "PowerShell(roux check)") || !strings.Contains(got, "--json-schema {}") || strings.Contains(got, "--disallowedTools") {
		t.Errorf("claude edit args: %s", got)
	}
	c = (&Claude{}).args(Request{Prompt: "p"})
	if got := strings.Join(c, " "); !strings.Contains(got, "--disallowedTools Bash,PowerShell,Write") || strings.Contains(got, "Write,Edit --") {
		t.Errorf("claude read-only args: %s", got)
	}

	a := (&Antigravity{}).args(Request{Prompt: "p", Mode: Edit, AllowCommands: []string{"roux check"}})
	got = strings.Join(a, " ")
	if !strings.Contains(got, "--mode accept-edits") || !strings.Contains(got, `"allow":["command(roux check)"]`) || !strings.Contains(got, "--print-timeout 15m0s") {
		t.Errorf("agy edit args: %s", got)
	}
	a = (&Antigravity{}).args(Request{Prompt: "p"})
	if got := strings.Join(a, " "); !strings.Contains(got, "--mode plan") || strings.Contains(got, "--settings") {
		t.Errorf("agy read-only args: %s", got)
	}
	if got := strings.Join((&Claude{}).args(Request{Prompt: "the prompt"}), " "); strings.Contains(got, "the prompt") {
		t.Errorf("claude's prompt belongs on stdin, not the command line: %s", got)
	}
}

// A prompt too long for a Windows command line reaches agy through a file it may read.
func TestLongAgyPromptGoesToAFile(t *testing.T) {
	p, extra, cleanup, err := promptArgs(Request{Prompt: "short"})
	if err != nil || p != "short" || len(extra) != 0 {
		t.Fatalf("short prompt: %q %v %v", p, extra, err)
	}
	cleanup()

	long := strings.Repeat("diff line\n", maxArgPrompt/5)
	p, extra, cleanup, err = promptArgs(Request{Prompt: long})
	if err != nil || len(p) > 1000 || len(extra) != 2 || extra[0] != "--add-dir" {
		t.Fatalf("long prompt: %q %v %v", p, extra, err)
	}
	file := filepath.Join(extra[1], "prompt.md")
	if b, err := os.ReadFile(file); err != nil || string(b) != long || !strings.Contains(p, filepath.ToSlash(file)) {
		t.Fatalf("prompt file: %v", err)
	}
	cleanup()
	if _, err := os.Stat(extra[1]); !os.IsNotExist(err) {
		t.Fatal("the prompt file outlived the run")
	}
}

func TestGet(t *testing.T) {
	for _, id := range []string{"claude-code", "claude", "antigravity", "agy"} {
		if _, err := Get(id); err != nil {
			t.Errorf("Get(%q): %v", id, err)
		}
	}
	if _, err := Get("nope"); err == nil {
		t.Error("Get(nope) succeeded")
	}
	if !errors.Is(errors.Join(ErrDenied), ErrDenied) {
		t.Error("ErrDenied doesn't unwrap")
	}
}

// SPEC-gumbo-ledger SCN-005. Covers REQ-BUD-006, REQ-BUD-007, REQ-BUD-008, REQ-BUD-009.
func TestStatusLineSnapshot(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	soon, past := now.Add(2*time.Hour).Unix(), now.Add(-time.Hour).Unix()

	line, err := StatusLine([]byte(`{"model":{"display_name":"Opus"}}`), now)
	if err != nil || line != "Opus" {
		t.Fatalf("no rate limits: %q, %v", line, err)
	}
	if ws, _ := claudeBudget(now); ws != nil {
		t.Fatal("input without rate_limits saved a snapshot")
	}

	in := fmt.Sprintf(`{"model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":23.5,"resets_at":%d},"seven_day":{"used_percentage":41.2,"resets_at":%d}}}`, soon, past)
	line, err = StatusLine([]byte(in), now)
	if err != nil || line != "Opus · 5h 24% used · weekly 41% used" {
		t.Fatalf("line %q, %v", line, err)
	}
	ws, err := claudeBudget(now.Add(time.Minute))
	if err != nil || len(ws) != 1 || ws[0].Pool != "Claude" || ws[0].Window != "5h" || ws[0].RemainingPct != 76.5 ||
		!ws[0].AsOf.Equal(now) || ws[0].ResetsAt.Unix() != soon {
		t.Fatalf("budget %+v, %v", ws, err)
	}
	if _, err := StatusLine([]byte("not json"), now); err == nil {
		t.Fatal("garbage input gave no error")
	}
}

func TestResolvePrefersExeOverShim(t *testing.T) {
	look := func(string) (string, error) { return `C:\npm\claude.cmd`, nil }
	has := func(p string) bool { return p == `C:\local\claude.exe` }
	path := `C:\npm;C:\local`
	if p, shim := resolve("claude", "windows", path, look, has); p != `C:\local\claude.exe` || shim {
		t.Fatalf("got %s, %v", p, shim)
	}
	if p, shim := resolve("claude", "windows", `C:\npm`, look, has); p != `C:\npm\claude.cmd` || !shim {
		t.Fatalf("no exe: got %s, %v", p, shim)
	}
	if p, shim := resolve("claude", "linux", path, look, has); p != "claude" || shim {
		t.Fatalf("linux: got %s, %v", p, shim)
	}
	if p, _ := resolve(`C:\x\claude.cmd`, "windows", path, look, has); p != `C:\x\claude.cmd` {
		t.Fatalf("explicit path: got %s", p)
	}
}

// TestMain lets the test binary stand in for Claude Code: with GUMBO_FAKE_CLAUDE set, it reads
// its stdin and prints that file, as `claude -p --output-format stream-json` prints its events.
func TestMain(m *testing.M) {
	if f := os.Getenv("GUMBO_FAKE_CLAUDE"); f != "" {
		io.ReadAll(os.Stdin)
		b, err := os.ReadFile(f)
		if err != nil {
			os.Exit(3)
		}
		os.Stdout.Write(b)
		if msg := os.Getenv("GUMBO_FAKE_CLAUDE_FAIL"); msg != "" {
			// A run that stops early: Claude Code complains on stderr and exits non-zero.
			os.Stderr.WriteString(msg)
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runFakeClaude runs Claude.Run against a fake Claude Code that streams the given lines.
func runFakeClaude(t *testing.T, lines ...string) *Result {
	t.Helper()
	stream := filepath.Join(t.TempDir(), "stream.jsonl")
	if err := os.WriteFile(stream, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUMBO_FAKE_CLAUDE", stream)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r, err := (&Claude{Bin: exe}).Run(context.Background(), Request{Prompt: "p", Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A streamed result: claudeOK on one line, as stream-json prints it.
var claudeStreamResult = strings.ReplaceAll(claudeOK, "\n", "")

const claudeStreamInit = `{"type":"system","subtype":"init","model":"claude-opus-5-5"}`
const claudeStreamReply = `{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}`

func rateLimitEvent(window string, used float64, resets time.Time) string {
	return fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":%[1]q,"resetsAt":%[3]d,"unifiedWindows":{%[1]q:{"utilization":%[2]g,"resetsAt":%[3]d,"status":"allowed"}}}}`, window, used, resets.Unix())
}

func checkResult(t *testing.T, r *Result) {
	t.Helper()
	if r.Text == "" || string(r.Structured) != `{"decision":"approve","reasons":["ok"]}` || r.Turns != 2 ||
		r.InputTokens != 312 || r.OutputTokens != 100 || r.Model != "claude-opus-5-5" {
		t.Fatalf("result not read from the stream: %+v", r)
	}
}

// SPEC-gumbo-ledger-dispatch SCN-002. Covers REQ-LDP-002, REQ-LDP-004.
func TestHeadlessRunUpdatesAllowance(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	resets := time.Now().Add(72 * time.Hour).Truncate(time.Second)
	before := time.Now().Add(-time.Second)
	r := runFakeClaude(t, claudeStreamInit, claudeStreamReply, rateLimitEvent("seven_day", 0.3, resets), claudeStreamResult)
	checkResult(t, r)

	ws, err := (&Claude{}).Budget(context.Background())
	if err != nil || len(ws) != 1 || ws[0].Window != "weekly" || ws[0].Pool != "Claude" ||
		ws[0].RemainingPct < 69.999 || ws[0].RemainingPct > 70.001 || !ws[0].ResetsAt.Equal(resets) ||
		ws[0].AsOf.Before(before) || ws[0].AsOf.After(time.Now()) {
		t.Fatalf("budget %+v, %v", ws, err)
	}
}

// SPEC-gumbo-ledger-dispatch SCN-003. Covers REQ-LDP-003, REQ-LDP-004.
func TestHeadlessRunWithoutAllowanceKeepsSnapshot(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	in := fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":10,"resets_at":%d}}}`, now.Add(time.Hour).Unix())
	if _, err := StatusLine([]byte(in), now); err != nil {
		t.Fatal(err)
	}
	path, _ := snapshotPath()
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	unrecognised := []string{
		`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"}}`,
		`{"type":"rate_limit_event","rate_limit_info":{"rateLimitType":"five_hour","utilization":0.5,"resetsAt":1}}`,
		`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":"lots","resetsAt":1}}}}`,
		`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":45,"resetsAt":1}}}}`,
		`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.5}}}}`,
		`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"overage":{"utilization":0.5,"resetsAt":1}}}}`,
		`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":[]}}`,
		`{"type":"rate_limit_event","rate_limit_info":[]}`,
	}
	for _, lines := range [][]string{
		{claudeStreamInit, claudeStreamReply, claudeStreamResult},
		append(append([]string{claudeStreamInit}, unrecognised...), claudeStreamResult),
	} {
		checkResult(t, runFakeClaude(t, lines...))
		if now, err := os.ReadFile(path); err != nil || string(now) != string(saved) {
			t.Fatalf("the snapshot changed: %s, %v", now, err)
		}
	}
}

// SPEC-gumbo-ledger-dispatch SCN-004. Covers REQ-LDP-005, REQ-LDP-006.
func TestHeadlessRunKeepsLastReportAndOtherWindows(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	fiveReset, weekReset := now.Add(time.Hour), now.Add(48*time.Hour)
	in := fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":%d},"seven_day":{"used_percentage":20,"resets_at":%d}}}`, fiveReset.Unix(), weekReset.Unix())
	if _, err := StatusLine([]byte(in), now); err != nil {
		t.Fatal(err)
	}
	checkResult(t, runFakeClaude(t, claudeStreamInit, rateLimitEvent("seven_day", 0.3, weekReset), claudeStreamReply,
		rateLimitEvent("seven_day", 0.31, weekReset), claudeStreamResult))

	snap, err := readSnapshot()
	if err != nil || snap == nil || len(snap.Windows) != 2 {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
	five, week := snap.Windows[0], snap.Windows[1]
	if five.Window != "5h" || five.UsedPct != 12 || !five.ResetsAt.Equal(fiveReset) || !five.SeenAt.Equal(now) {
		t.Errorf("five-hour window changed: %+v", five)
	}
	if week.Window != "weekly" || week.UsedPct < 30.999 || week.UsedPct > 31.001 || !week.ResetsAt.Equal(weekReset) || week.SeenAt.Before(now) {
		t.Errorf("weekly window isn't the last report: %+v", week)
	}
	ws, _ := claudeBudget(now)
	if len(ws) != 2 || ws[0].Window != "5h" || !ws[0].AsOf.Equal(now) {
		t.Errorf("budget %+v", ws)
	}
}

// SPEC-gumbo-ledger-dispatch SCN-005. Covers REQ-LDP-007: the windows come from
// rate_limit_info.unifiedWindows, and entries other than five_hour and seven_day are ignored.
func TestHeadlessRunReadsUnifiedWindows(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	ev := `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1738857600,"rateLimitType":"seven_day","unifiedWindows":{"seven_day":{"utilization":0.3,"resetsAt":1738857600,"status":"allowed"},"seven_day_overage_included":{"utilization":0.5,"resetsAt":1738857600,"status":"allowed"}}}}`
	checkResult(t, runFakeClaude(t, claudeStreamInit, claudeStreamReply, ev, claudeStreamResult))

	snap, err := readSnapshot()
	if err != nil || snap == nil || len(snap.Windows) != 1 {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
	w := snap.Windows[0]
	if w.Window != "weekly" || w.UsedPct < 29.999 || w.UsedPct > 30.001 || !w.ResetsAt.Equal(time.Unix(1738857600, 0)) {
		t.Fatalf("weekly window %+v", w)
	}
}

// Covers REQ-LDP-007: one event can report both windows.
func TestParseRateLimitEventReadsBothWindows(t *testing.T) {
	seen := time.Now()
	ws := parseRateLimitEvent([]byte(`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.25,"resetsAt":1738425600},"seven_day":{"utilization":1,"resetsAt":1738857600},"other":{"utilization":0.9,"resetsAt":1}}}}`), seen)
	if len(ws) != 2 || ws[0].Window != "5h" || ws[0].UsedPct != 25 || !ws[0].ResetsAt.Equal(time.Unix(1738425600, 0)) ||
		ws[1].Window != "weekly" || ws[1].UsedPct != 100 || !ws[1].ResetsAt.Equal(time.Unix(1738857600, 0)) {
		t.Fatalf("windows %+v", ws)
	}
}

// Covers REQ-LDP-004: a stream without a result event is a failed run, not an empty success.
func TestParseClaudeStreamNeedsResult(t *testing.T) {
	if _, _, err := parseClaudeStream([]byte(claudeStreamInit+"\n"+claudeStreamReply), time.Now()); err == nil {
		t.Fatal("a stream with no result parsed as success")
	}
	r, ws, err := parseClaudeStream([]byte(claudeStreamResult), time.Now())
	if err != nil || len(ws) != 0 {
		t.Fatalf("%v, %v", ws, err)
	}
	checkResult(t, r)
}

// Covers REQ-LDP-004: a run that stops after its init line (a timeout, a crash) reports why it
// stopped, not that its stream had no result.
func TestHeadlessRunKeepsCommandError(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	stream := filepath.Join(t.TempDir(), "stream.jsonl")
	if err := os.WriteFile(stream, []byte(claudeStreamInit+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUMBO_FAKE_CLAUDE", stream)
	t.Setenv("GUMBO_FAKE_CLAUDE_FAIL", "stopped early")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	_, err = (&Claude{Bin: exe}).Run(context.Background(), Request{Prompt: "p", Timeout: time.Minute})
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !strings.Contains(err.Error(), "stopped early") {
		t.Fatalf("the command's error was lost: %v", err)
	}
}

// Covers REQ-LDP-002: a headless run saves the windows it saw, but a saved reading taken after
// the run's own report of that window stays; a newer report from the run still replaces it.
func TestHeadlessRunKeepsNewerSavedWindow(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	t1 := time.Now().UTC().Truncate(time.Second)
	t2, t3 := t1.Add(time.Minute), t1.Add(2*time.Minute)
	weekReset := t1.Add(48 * time.Hour)
	in := fmt.Sprintf(`{"rate_limits":{"seven_day":{"used_percentage":95,"resets_at":%d}}}`, weekReset.Unix())
	if _, err := StatusLine([]byte(in), t2); err != nil {
		t.Fatal(err)
	}
	older := savedWindow{Window: "weekly", UsedPct: 30, ResetsAt: weekReset, SeenAt: t1}
	if err := saveWindows(map[string]savedWindow{"weekly": older}, t3); err != nil {
		t.Fatal(err)
	}
	ws, err := claudeBudget(t3)
	if err != nil || len(ws) != 1 || ws[0].RemainingPct != 5 || !ws[0].AsOf.Equal(t2) {
		t.Fatalf("an older reading replaced a newer one: %+v, %v", ws, err)
	}

	newer := savedWindow{Window: "weekly", UsedPct: 97, ResetsAt: weekReset, SeenAt: t3}
	if err := saveWindows(map[string]savedWindow{"weekly": newer}, t3); err != nil {
		t.Fatal(err)
	}
	ws, err = claudeBudget(t3)
	if err != nil || len(ws) != 1 || ws[0].RemainingPct < 2.999 || ws[0].RemainingPct > 3.001 || !ws[0].AsOf.Equal(t3) {
		t.Fatalf("a newer reading didn't replace an older one: %+v, %v", ws, err)
	}
}

// Covers REQ-BUD-008: a status line input without the weekly window keeps the weekly reading a
// headless run saved, so --min-remaining still sees it.
func TestStatusLineKeepsWindowsItDoesntReport(t *testing.T) {
	t.Setenv("GUMBO_HOME", t.TempDir())
	t1 := time.Now().UTC().Truncate(time.Second)
	t2 := t1.Add(time.Minute)
	fiveReset, weekReset := t1.Add(time.Hour), t1.Add(48*time.Hour)
	week := savedWindow{Window: "weekly", UsedPct: 90, ResetsAt: weekReset, SeenAt: t1}
	if err := saveWindows(map[string]savedWindow{"weekly": week}, t1); err != nil {
		t.Fatal(err)
	}
	in := fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":10,"resets_at":%d}}}`, fiveReset.Unix())
	if _, err := StatusLine([]byte(in), t2); err != nil {
		t.Fatal(err)
	}
	ws, err := claudeBudget(t2)
	if err != nil || len(ws) != 2 || ws[0].Window != "5h" || ws[0].RemainingPct != 90 || !ws[0].AsOf.Equal(t2) ||
		ws[1].Window != "weekly" || ws[1].RemainingPct != 10 || !ws[1].AsOf.Equal(t1) {
		t.Fatalf("budget %+v, %v", ws, err)
	}
}

// covers REQ-GRD-001
func TestClaudeGetsHooksInPerRunSettings(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "gumbo dir", "gumbo.exe")
	args := (&Claude{}).args(Request{Prompt: "p", Mode: Edit, Hooks: []Hook{{
		Event: "PreToolUse", Tools: []string{"Bash", "PowerShell"}, Command: exe,
		Args: []string{"hook", "no-verify", "--host", "claude-code"}, Timeout: 10,
	}}})
	var settings string
	for i, a := range args {
		if a == "--settings" && i+1 < len(args) {
			settings = args[i+1]
		}
	}
	var got struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type      string   `json:"type"`
				Command   string   `json:"command"`
				Args      []string `json:"args"`
				OnFailure string   `json:"onFailure"`
				Timeout   int      `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(settings), &got); err != nil {
		t.Fatalf("settings %q: %v", settings, err)
	}
	g := got.Hooks["PreToolUse"]
	if len(g) != 1 || g[0].Matcher != "Bash|PowerShell" || len(g[0].Hooks) != 1 {
		t.Fatalf("settings: %s", settings)
	}
	h := g[0].Hooks[0]
	if h.Type != "command" || h.Command != exe || strings.Join(h.Args, " ") != "hook no-verify --host claude-code" ||
		h.OnFailure != "block" || h.Timeout != 10 || strings.ContainsAny(settings, "\r\n") {
		t.Fatalf("hook: %+v", h)
	}
	if got := strings.Join((&Claude{}).args(Request{Prompt: "p", Mode: Edit}), " "); strings.Contains(got, "--settings") {
		t.Errorf("settings without hooks: %s", got)
	}
}

// Antigravity CLI would ignore hooks in per-run settings, so a run given some never starts.
// covers REQ-GRD-002
func TestAntigravityRefusesPerRunHooks(t *testing.T) {
	_, err := (&Antigravity{Bin: "agy-that-must-not-run"}).Run(context.Background(), Request{Prompt: "p", Hooks: []Hook{{Event: "PreToolUse"}}})
	if err == nil || !strings.Contains(err.Error(), "plugin") {
		t.Fatalf("err %v", err)
	}
}

// covers REQ-GRD-002
func TestParsePluginList(t *testing.T) {
	cases := []struct {
		name, out string
		on        bool
		bad       bool
	}{
		{"text disabled", "Installed plugins:\n  gumbo@local  0.0.1  disabled\n  other  1.0  enabled\n", false, false},
		{"text enabled", "gumbo (0.0.1) - enabled\nother (1.0) - disabled\n", true, false},
		{"block", "gumbo\n  version: 0.0.1\n  status: Disabled\nother\n  status: enabled\n", false, false},
		{"missing", "other  1.0  enabled\n", false, false},
		{"unclear", "gumbo  0.0.1\n", false, true},
		{"json", `[{"name":"gumbo","enabled":true}]`, true, false},
		{"json wrapped", `{"plugins":[{"name":"gumbo","status":"disabled"}]}`, false, false},
		{"not gumbo-extra", "gumbo-extra  enabled\n", false, false},
	}
	for _, c := range cases {
		on, err := parsePluginList([]byte(c.out), "gumbo")
		if on != c.on || (err != nil) != c.bad {
			t.Errorf("%s: on %v, err %v", c.name, on, err)
		}
	}
}

// covers REQ-GRD-004
func TestVersionProblem(t *testing.T) {
	cases := []struct {
		id, version, want string
	}{
		{"claude-code", "2.1.337 (Claude Code)", ""},
		{"claude-code", "2.2.0 (Claude Code)", ""},
		{"claude-code", "2.1.300 (Claude Code)", "2.1.300; Gumbo's guards were probed on 2.1.337"},
		{"claude-code", "", "couldn't read claude-code's version; Gumbo's guards need 2.1.337"},
		{"antigravity", "agy version 1.5.31", ""},
		{"antigravity", "1.5.4", "1.5.4"},
		{"antigravity", "1.10.0", ""},
		{"other", "", ""},
	}
	for _, c := range cases {
		got := VersionProblem(c.id, c.version)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s %q: %q, want %q", c.id, c.version, got, c.want)
		}
	}
}
