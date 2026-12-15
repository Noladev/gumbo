// Package engine runs a coding agent headless, on the operator's own subscription, behind one
// contract: describe what's installed and logged in, run a prompt, and return a normalized
// result. Every primitive that needs a model goes through here, so the rules live in one place:
//
//   - Subscriptions only. Engines start with every API-key variable removed, and Claude Code
//     refuses to run unless its login is a claude.ai subscription.
//   - A clean environment. Variables a host session (Claude Code, an IDE) sets for its own
//     children are removed, so an engine started from inside one behaves like a normal CLI.
//   - Denials are failures. An engine that reports success after a needed action was denied
//     has not succeeded; Result.Denied says so and primitives treat it as an error.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Mode says what the engine may change.
type Mode int

const (
	// ReadOnly lets the engine read the workspace and nothing else.
	ReadOnly Mode = iota
	// Edit lets the engine edit files in the workspace and run AllowCommands exactly.
	Edit
)

// Request is one headless run.
type Request struct {
	Prompt        string
	Dir           string          // working directory; the engine's workspace
	Mode          Mode            // ReadOnly by default
	Schema        json.RawMessage // optional JSON Schema the final answer must match
	AllowCommands []string        // exact shell command lines the engine may run (Edit mode)
	Model         string          // optional; the engine's default otherwise
	Timeout       time.Duration   // 0 means 15 minutes
	Hooks         []Hook          // run in the run's own settings; an engine that can't take them refuses the run
}

// Result is a run's normalized outcome.
type Result struct {
	Engine       string
	Version      string
	Model        string
	Text         string          // the final answer as text
	Structured   json.RawMessage // the final answer as JSON, when a Schema was given
	Denied       []string        // actions the engine wanted but wasn't allowed
	Turns        int
	InputTokens  int
	OutputTokens int
	Duration     time.Duration
}

// Info is what Describe reports.
type Info struct {
	ID             string
	Version        string
	LoggedIn       bool
	Subscription   bool      // logged in with a subscription, not an API key
	LoginExpiresAt time.Time // zero when the engine doesn't say
	Problem        string    // why this engine can't run now, in words a person can act on
}

// Window is one allowance window of one model pool, as the engine reports it (SPEC-gumbo-ledger).
type Window struct {
	Pool         string    // the engine's name for the pool of models sharing the limit
	Window       string    // e.g. "5h", "weekly"
	RemainingPct float64   // 0-100
	ResetsAt     time.Time // zero when the engine doesn't say or the window hasn't started
	AsOf         time.Time // when the reading was taken, if not just now (a saved snapshot)
}

// Engine is one coding agent CLI.
type Engine interface {
	ID() string
	Describe(ctx context.Context) Info
	Run(ctx context.Context, req Request) (*Result, error)
	// Budget reports the remaining allowance. nil with no error means the engine can't say.
	Budget(ctx context.Context) ([]Window, error)
}

// ErrDenied is returned (wrapped) when a run finished but the engine was denied an action.
var ErrDenied = errors.New("engine was denied an action it needed")

// Get returns the engine with this ID.
func Get(id string) (Engine, error) {
	switch id {
	case "claude-code", "claude":
		return &Claude{Bin: binFromEnv("GUMBO_CLAUDE_BIN", "claude")}, nil
	case "antigravity", "agy":
		return &Antigravity{Bin: binFromEnv("GUMBO_AGY_BIN", "agy")}, nil
	}
	return nil, fmt.Errorf("unknown engine %q (have: claude-code, antigravity)", id)
}

func binFromEnv(env, def string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	return def
}

// keep lists variables with a host-like prefix that engines still need.
var keep = map[string]bool{
	"CLAUDE_CODE_OAUTH_TOKEN": true, // the subscription token for unattended runs
	"CLAUDE_CONFIG_DIR":       true, // where the operator's own login lives
}

// CleanEnv returns env without API keys and without the variables host sessions set for
// their children. It works on any KEY=VALUE list, so it is testable without touching os.Environ.
func CleanEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		ku := strings.ToUpper(k) // Windows variable names are case-insensitive
		switch {
		case keep[ku]:
		case strings.HasPrefix(ku, "ANTHROPIC_"), // API keys, base URLs, custom headers
			strings.HasPrefix(ku, "CLAUDE"), // CLAUDECODE, CLAUDE_CODE_*, CLAUDE_AGENT_SDK_*, ...
			strings.HasPrefix(ku, "GEMINI_API_KEY"),
			strings.HasPrefix(ku, "GOOGLE_API_KEY"),
			strings.HasPrefix(ku, "OPENAI_API_KEY"):
			continue
		}
		out = append(out, kv)
	}
	return out
}

// command builds an exec.Cmd with a clean environment in the request's directory.
func command(ctx context.Context, dir, bin string, args ...string) *exec.Cmd {
	path, shim := resolve(bin, runtime.GOOS, os.Getenv("PATH"), exec.LookPath, fileExists)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = CleanEnv(os.Environ())
	if shim {
		for _, a := range args {
			if strings.ContainsAny(a, "\r\n") {
				// cmd.exe ends a batch file's command line at the first newline, silently
				// dropping every argument after it (found when a prompt lost --output-format).
				cmd.Err = fmt.Errorf("%s is a batch-file shim, which can't take multi-line arguments; install the engine's .exe or put it first on PATH", path)
				break
			}
		}
	}
	return cmd
}

// resolve finds bin like exec.LookPath, but on Windows prefers a real .exe anywhere on PATH
// over a .cmd or .bat shim (npm installs both). shim reports a batch file that remains.
func resolve(bin, goos, pathEnv string, look func(string) (string, error), exists func(string) bool) (string, bool) {
	found, err := look(bin)
	if goos != "windows" || err != nil || strings.ContainsAny(bin, `\/`) {
		return bin, false
	}
	ext := strings.ToLower(filepath.Ext(found))
	if ext != ".cmd" && ext != ".bat" {
		return found, false
	}
	// Windows rules whatever the build platform, so this is testable everywhere.
	for _, d := range strings.Split(pathEnv, ";") {
		d = strings.Trim(d, `" `)
		if exe := strings.TrimRight(d, `\/`) + `\` + bin + ".exe"; d != "" && exists(exe) {
			return exe, false
		}
	}
	return found, true
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// runJSON runs a command and returns its stdout, with stderr folded into any error.
func runJSON(cmd *exec.Cmd) ([]byte, error) {
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 2000 {
			msg = msg[:2000] + "…"
		}
		return out, fmt.Errorf("%s: %w: %s", cmd.Path, err, msg)
	}
	return out, nil
}

func timeout(d time.Duration) time.Duration {
	if d <= 0 {
		return 15 * time.Minute
	}
	return d
}

func unique(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
