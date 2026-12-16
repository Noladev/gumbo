// Command gumbo is the CLI for Gumbo's shared machinery: hook guardrails, plugin
// packaging and run records.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/clean"
	"github.com/Noladev/gumbo/internal/dispatch"
	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/feed"
	"github.com/Noladev/gumbo/internal/history"
	"github.com/Noladev/gumbo/internal/hook"
	"github.com/Noladev/gumbo/internal/intake"
	"github.com/Noladev/gumbo/internal/lagniappe"
	"github.com/Noladev/gumbo/internal/ledger"
	"github.com/Noladev/gumbo/internal/pack"
	"github.com/Noladev/gumbo/internal/record"
	"github.com/Noladev/gumbo/internal/setup"
)

const version = "0.0.1"

const usage = `gumbo: a governed software micro-factory for solo builders and small teams, on your subscriptions.

Usage:
  gumbo hook <guard> [--host claude-code|antigravity]   run a guardrail (reads the host's hook JSON on stdin)
                                                      after-tool guards take arguments: check-after-edit --paths specs -- roux check
  gumbo pack [--check] [--src plugin] [--out plugins/gumbo]   generate the plugin for every host
  gumbo record validate <file>...                     validate run records
  gumbo engines                                       which engines are installed and logged in
  gumbo lagniappe --engine ID --spec FILE [--diff FILE | --base REF] [--model M] [--min-remaining PCT]
                  [--exclude GLOB]... [--task NAME] [--rulings FILE]...
                                                      scope-judge a spec, or a change against it;
                                                      --exclude leaves matching files out of the diff
                                                      ('*.snap' in any folder, testdata/ and all under it);
                                                      --task judges the change as building one task of the
                                                      spec, by task ID or by heading ("Milestone 2");
                                                      --rulings gives the judge rulings made after the spec,
                                                      which win over it (a later file over an earlier one);
                                                      exit 0 approve, 1 veto,
                                                      2 not started (budget below --min-remaining,
                                                      --exclude left nothing to judge, no such task,
                                                      or a rulings file can't be read),
                                                      3 no verdict (the judge errored, timed out, was
                                                      denied an action or didn't answer with a verdict)
  gumbo dispatch --spec FILE --author ID --judge ID [--base REF] [--max-minutes 30] [--min-remaining PCT]
                 [--pr [--ci-minutes 30] [--ci-ignore NAME,NAME]]
                                                      build a spec on a fresh branch; checks, review, one retry;
                                                      --pr pushes, opens a draft pull request and sends CI
                                                      failures back to the author at most twice;
                                                      --ci-ignore names CI checks it doesn't wait for;
                                                      exit 0 ready, 1 not ready, 2 not started
  gumbo checks [--run [--locked SHA]]                 print the commands in .gumbo/checks and their lock hash;
                                                      --run runs them as a dispatch does, in the repo's top level;
                                                      --locked runs none unless the list still has that hash;
                                                      exit 0 listed or all passed, 1 a check failed, 2 no checks
                                                      or a changed list
  gumbo intake --author ID --judge ID [--label approved] [--limit 1] [--max-minutes 30]
               [--min-remaining PCT] [--ci-minutes 30] [--ci-ignore NAME,NAME] [--model M]
                                                      dispatch the oldest approved issue naming a spec, with --pr,
                                                      and report back on it; exit 0 ok, 1 an issue failed,
                                                      2 not started
  gumbo clean [--apply]                               list the worktrees, local branches and pushed branches of
                                                      dispatches whose pull request is merged or closed, and what
                                                      is kept and why; --apply removes them (intake does this
                                                      first); exit 0 ok, 1 an item couldn't be removed
  gumbo setup [--apply]                               plan the gumbo ruleset on the default branch: no deletion
                                                      or force push, a reviewed pull request, linear history,
                                                      passing checks; and safe settings: merged branches deleted,
                                                      no merge commits, read-only workflow tokens, Dependabot
                                                      alerts and security updates, and on a public repository
                                                      secret scanning, push protection and private reporting;
                                                      --apply makes each change; never loosens a stricter rule
                                                      or setting; exit 0 ok, 1 the forge refused a change
  gumbo history [--json] [--out FILE]               a Markdown page of every dispatch pull request and its
                                                      outcome, from the forge only; --out writes it to FILE;
                                                      --json the dispatch feed of those pull requests instead
  gumbo feed                                          a JSON feed of what each local dispatch did, step by step,
                                                      from .gumbo/runs/ alone (schemas/dispatch-feed.v0.schema.json)
  gumbo statusline                                    Claude Code status line that records its allowance
  gumbo budget                                        remaining allowance per engine, pool and window
  gumbo ledger [--runs DIR] [--since 168h]            what runs cost, per engine and per spec
  gumbo version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "dispatch":
		var code int
		code, err = runDispatch(os.Args[2:], os.Stdout)
		if err == nil {
			os.Exit(code)
		}
	case "checks":
		var code int
		code, err = runChecks(os.Args[2:], os.Stdout)
		if err == nil {
			os.Exit(code)
		}
	case "intake":
		var code int
		code, err = runIntake(os.Args[2:], os.Stdout)
		if err == nil {
			os.Exit(code)
		}
	case "clean":
		var code int
		code, err = runClean(os.Args[2:], os.Stdout)
		if err == nil {
			os.Exit(code)
		}
	case "setup":
		var code int
		code, err = runSetup(os.Args[2:], os.Stdout)
		if err == nil {
			os.Exit(code)
		}
	case "history":
		err = runHistory(os.Args[2:], os.Stdout)
	case "feed":
		err = runFeed(os.Args[2:], os.Stdout)
	case "statusline":
		err = runStatusLine(os.Stdin, os.Stdout)
	case "hook":
		var code int
		code, err = runHook(os.Args[2:], os.Stdin, os.Stdout, os.Stderr)
		if err == nil && code != 0 {
			os.Exit(code)
		}
	case "pack":
		err = runPack(os.Args[2:])
	case "record":
		err = runRecord(os.Args[2:])
	case "engines":
		err = runEngines()
	case "lagniappe":
		var code int
		code, err = runLagniappe(os.Args[2:], os.Stdout)
		if err == nil && code != 0 {
			os.Exit(code)
		}
	case "budget":
		printBudget(os.Stdout, []string{"claude-code", "antigravity"}, engine.Get)
	case "ledger":
		err = runLedger(os.Args[2:], os.Stdout)
	case "version", "--version":
		fmt.Println("gumbo", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("unknown command %q\n\n%s", os.Args[1], usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gumbo:", err)
		os.Exit(1)
	}
}

// runHook runs a guard and returns the exit code for the host. An after-tool guard never
// blocks because Gumbo itself failed: it reports on stderr and exits 0 with nothing to say.
// A before-tool guard fails closed: if it can't read, parse or answer its input, it blocks
// the call with a reason naming the error (see failClosed).
func runHook(args []string, in io.Reader, out, errOut io.Writer) (int, error) {
	if len(args) < 1 {
		return 0, fmt.Errorf("hook: name a guard (have: %v)", hook.Names())
	}
	name := args[0]
	guard, ok := hook.Lookup(name)
	if !ok {
		return 0, fmt.Errorf("hook: unknown guard %q (have: %v)", name, hook.Names())
	}
	host, rest := splitHost(args[1:])
	if guard.After == nil && len(rest) > 0 {
		return 0, fmt.Errorf("hook: guard %q takes no arguments, got %q", name, rest)
	}
	fail := func(err error) (int, error) {
		if guard.After != nil {
			fmt.Fprintln(errOut, "gumbo hook (no decision made):", err)
			return 0, nil
		}
		return failClosed(hook.Host(host), err, out, errOut), nil
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return fail(fmt.Errorf("reading the hook input: %w", err))
	}
	ev, err := hook.Parse(data, hook.Host(host))
	if err != nil {
		return fail(err)
	}
	if host == "" {
		host = string(ev.Host)
	}
	var d hook.Decision
	if guard.After != nil {
		report, err := guard.After(ev, rest, errOut)
		if err != nil {
			fmt.Fprintln(errOut, "gumbo hook (nothing reported):", err)
		}
		d.Report = report
	} else if d, err = checkSafely(guard, ev); err != nil {
		return fail(err)
	}
	var buf bytes.Buffer
	if err := hook.Respond(&buf, ev, d); err != nil {
		return fail(err)
	}
	if _, err := out.Write(buf.Bytes()); err != nil {
		return fail(err)
	}
	return 0, nil
}

// checkSafely runs a before-tool guard, turning a panic into an error so the call is
// blocked rather than let through by a crashed hook.
func checkSafely(guard hook.Guard, ev *hook.Event) (d hook.Decision, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("guard %q crashed: %v", guard.Name, r)
		}
	}()
	return guard.Check(ev), nil
}

// failClosed blocks a tool call a before-tool guard couldn't decide, in the host's dialect:
// Antigravity gets a deny decision naming the error and exit 0 (a failing hook lets the call
// through there); Claude Code, or a host Gumbo can't tell, gets the reason on stderr and
// exit 2, which blocks the call.
func failClosed(host hook.Host, err error, out, errOut io.Writer) int {
	reason := "Gumbo: the guard couldn't decide, so it blocked this call: " + err.Error()
	if host == hook.Antigravity {
		ev := &hook.Event{Host: hook.Antigravity, Name: "PreToolUse"}
		if rerr := hook.Respond(out, ev, hook.Decision{Deny: true, Reason: reason}); rerr == nil {
			return 0
		}
	}
	fmt.Fprintln(errOut, reason)
	return 2
}

// splitHost pulls --host out of a guard's arguments (before any "--"), leaving the rest
// for the guard itself.
func splitHost(args []string) (host string, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return host, append(rest, args[i:]...)
		case a == "--host" && i+1 < len(args):
			host = args[i+1]
			i++
		case strings.HasPrefix(a, "--host="):
			host = strings.TrimPrefix(a, "--host=")
		default:
			rest = append(rest, a)
		}
	}
	return host, rest
}

func runPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	check := fs.Bool("check", false, "report drift instead of writing; exit 1 if generated files are stale")
	src := fs.String("src", "plugin", "plugin source directory")
	out := fs.String("out", "plugins/gumbo", "generated plugin directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files, err := pack.Build(*src)
	if err != nil {
		return err
	}
	if *check {
		drift, err := pack.Check(*out, files)
		if err != nil {
			return err
		}
		if len(drift) > 0 {
			for _, d := range drift {
				fmt.Println(d)
			}
			return fmt.Errorf("%s is out of date with %s; run `gumbo pack`", *out, *src)
		}
		fmt.Printf("%s is up to date (%d files)\n", *out, len(files))
		return nil
	}
	if err := pack.Write(*out, files); err != nil {
		return err
	}
	fmt.Printf("wrote %d files to %s\n", len(files), *out)
	return nil
}

func runRecord(args []string) error {
	if len(args) < 2 || args[0] != "validate" {
		return fmt.Errorf("usage: gumbo record validate <file>...")
	}
	failed := 0
	for _, p := range args[1:] {
		data, err := os.ReadFile(p)
		if err == nil {
			_, err = record.Parse(data)
		}
		if err != nil {
			failed++
			fmt.Printf("FAIL %s: %v\n", p, err)
			continue
		}
		fmt.Printf("ok   %s\n", p)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d run records invalid", failed, len(args)-1)
	}
	return nil
}

func runEngines() error {
	ready := 0
	for _, id := range []string{"claude-code", "antigravity"} {
		eng, _ := engine.Get(id)
		info := eng.Describe(context.Background())
		switch {
		case info.Problem != "":
			fmt.Printf("%-12s %-10s %s\n", id, info.Version, info.Problem)
		default:
			ready++
			exp := ""
			if !info.LoginExpiresAt.IsZero() {
				exp = fmt.Sprintf(" (login good until %s)", info.LoginExpiresAt.Format("2006-01-02"))
			}
			fmt.Printf("%-12s %-10s ready, subscription%s\n", id, info.Version, exp)
		}
	}
	if ready == 0 {
		return fmt.Errorf("no engine is ready")
	}
	return nil
}

// paths is a repeatable flag: each use adds one file, in the order given (REQ-RUL-003).
type paths []string

func (p *paths) String() string { return strings.Join(*p, ",") }

func (p *paths) Set(v string) error {
	if v == "" {
		return fmt.Errorf("a path can't be empty")
	}
	*p = append(*p, v)
	return nil
}

// globs is a repeatable flag: each use adds one glob (REQ-EXC-002).
type globs []string

func (g *globs) String() string { return strings.Join(*g, ",") }

func (g *globs) Set(v string) error {
	if v == "" {
		return fmt.Errorf("a glob can't be empty")
	}
	for _, part := range strings.Split(strings.TrimSuffix(v, "/"), "/") {
		if _, err := path.Match(part, ""); err != nil {
			return fmt.Errorf("%q isn't a valid glob", v)
		}
	}
	*g = append(*g, v)
	return nil
}

// runLagniappe returns the exit code: 0 approve, 1 veto, 2 not started (the budget guard, or
// every file of the diff excluded, REQ-EXC-006), 3 no verdict (REQ-NOV-003).
func runLagniappe(args []string, w io.Writer) (int, error) {
	fs := flag.NewFlagSet("lagniappe", flag.ContinueOnError)
	engID := fs.String("engine", "", "engine to judge with: claude-code or antigravity (use a different family from the author)")
	specPath := fs.String("spec", "", "the spec to judge, or to judge the change against")
	diffPath := fs.String("diff", "", "a diff file to judge against the spec")
	base := fs.String("base", "", "judge `git diff BASE...HEAD` against the spec")
	model := fs.String("model", "", "model to ask for (the engine's default otherwise)")
	runs := fs.String("runs", filepath.Join(".gumbo", "runs"), "directory for run records")
	timeout := fs.Duration("timeout", 10*time.Minute, "give up after this long (no verdict)")
	minRemaining := fs.Float64("min-remaining", 0, "don't start if any allowance window has less than this percentage left")
	var exclude globs
	fs.Var(&exclude, "exclude", "leave files matching this glob out of the judged diff (repeatable)")
	taskName := fs.String("task", "", "the diff builds only this task of the spec: a task ID, or a heading's text or its start")
	var rulingsPaths paths
	fs.Var(&rulingsPaths, "rulings", "a file of rulings made after the spec, which win over it (repeatable; a later file wins over an earlier one)")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if *engID == "" || *specPath == "" {
		return 0, fmt.Errorf("lagniappe: --engine and --spec are required")
	}
	if len(exclude) > 0 && *diffPath == "" && *base == "" {
		return 0, fmt.Errorf("lagniappe: --exclude needs a diff to filter; give --diff or --base")
	}
	if *taskName != "" && *diffPath == "" && *base == "" {
		// A task narrows a judged change, not a spec review (REQ-LGT-005).
		return 0, fmt.Errorf("lagniappe: --task needs a change to judge; give --diff or --base")
	}
	if *minRemaining < 0 || *minRemaining > 100 {
		return 0, fmt.Errorf("lagniappe: --min-remaining must be between 0 and 100")
	}
	eng, err := getEngine(*engID)
	if err != nil {
		return 0, err
	}
	spec, err := os.ReadFile(*specPath)
	if err != nil {
		return 0, err
	}
	var rulings []lagniappe.Ruling
	for _, p := range rulingsPaths {
		text, err := os.ReadFile(p)
		if err != nil {
			// The judge isn't started (REQ-RUL-004).
			fmt.Fprintf(w, "lagniappe: NOT STARTED: can't read rulings file %s: %v\n", filepath.ToSlash(p), err)
			return 2, nil
		}
		rulings = append(rulings, lagniappe.Ruling{Path: filepath.ToSlash(p), Text: string(text)})
	}
	var task string
	if *taskName != "" {
		var ok bool
		if task, ok = lagniappe.FindTask(string(spec), *taskName); !ok {
			// The judge isn't started (REQ-LGT-003).
			fmt.Fprintf(w, "lagniappe: NOT STARTED: %q wasn't found in %s, as a task ID or a heading\n", *taskName, filepath.ToSlash(*specPath))
			return 2, nil
		}
	}
	var diff []byte
	switch {
	case *diffPath != "" && *base != "":
		return 0, fmt.Errorf("lagniappe: give --diff or --base, not both")
	case *diffPath != "":
		if diff, err = os.ReadFile(*diffPath); err != nil {
			return 0, err
		}
	case *base != "":
		gitArgs := []string{"diff"}
		if len(exclude) > 0 {
			// Paths the globs can be matched against, whatever the user's diff settings.
			gitArgs = append(gitArgs, "--src-prefix=a/", "--dst-prefix=b/")
		}
		if diff, err = exec.Command("git", append(gitArgs, *base+"...HEAD")...).Output(); err != nil {
			return 0, fmt.Errorf("lagniappe: git diff %s...HEAD: %v", *base, err)
		}
		if len(diff) == 0 {
			return 0, fmt.Errorf("lagniappe: no changes between %s and HEAD", *base)
		}
	}
	dir, _ := os.Getwd()
	ctx := context.Background()
	out := lagniappe.Judge(ctx, eng, eng.Describe(ctx), lagniappe.Input{
		SpecPath: filepath.ToSlash(*specPath), Spec: string(spec), Diff: string(diff),
		Dir: dir, Model: *model, Timeout: *timeout, MinRemaining: *minRemaining,
		Exclude: exclude, Task: task, Rulings: rulings,
	})
	if task != "" {
		out.Record.Subject.Task = task // REQ-LGT-004
	}

	for _, n := range out.Notices {
		fmt.Fprintln(w, "note:", n)
	}
	code := 1
	verdict := "VETO"
	switch {
	case out.Blocked != "":
		code, verdict = 2, "NOT STARTED: "+out.Blocked
	case out.NoVerdict != "":
		code, verdict = 3, "NO VERDICT: "+out.NoVerdict
	case out.Approved:
		code, verdict = 0, "APPROVE"
	}
	fmt.Fprintf(w, "lagniappe (%s, %s): %s\n", out.Record.Engine.ID, out.Record.Action, verdict)
	for _, r := range out.Reasons {
		fmt.Fprintln(w, "  -", r)
	}
	if len(out.Notes) > 0 {
		fmt.Fprintln(w, "notes (don't block):")
		for _, n := range out.Notes {
			fmt.Fprintln(w, "  ·", n)
		}
	}
	if err := out.Record.Validate(); err != nil {
		return 0, fmt.Errorf("lagniappe: built an invalid run record: %v", err)
	}
	if err := os.MkdirAll(*runs, 0o755); err != nil {
		return 0, err
	}
	data, _ := json.MarshalIndent(out.Record, "", "  ")
	file := filepath.Join(*runs, out.Record.ID+".json")
	if err := os.WriteFile(file, append(data, '\n'), 0o644); err != nil {
		return 0, err
	}
	fmt.Fprintln(w, "run record:", filepath.ToSlash(file))
	return code, nil
}

// getEngine is engine.Get, replaceable in tests.
var getEngine = engine.Get

// printBudget prints each engine's allowance windows, or "unknown" when the engine can't say
// (REQ-BUD-001, REQ-BUD-002).
func printBudget(w io.Writer, ids []string, get func(string) (engine.Engine, error)) {
	ctx := context.Background()
	for _, id := range ids {
		eng, err := get(id)
		if err != nil {
			fmt.Fprintf(w, "%-12s %v\n", id, err)
			continue
		}
		ws, err := eng.Budget(ctx)
		switch {
		case err != nil:
			fmt.Fprintf(w, "%-12s unknown (%v)\n", id, err)
		case ws == nil && id == "claude-code":
			fmt.Fprintf(w, "%-12s unknown (set `gumbo statusline` as Claude Code's status line to record it)\n", id)
		case ws == nil:
			fmt.Fprintf(w, "%-12s unknown (the engine doesn't report its allowance)\n", id)
		}
		for _, x := range ws {
			reset := "not started"
			if !x.ResetsAt.IsZero() {
				reset = "resets " + x.ResetsAt.Local().Format("2006-01-02 15:04")
			}
			if !x.AsOf.IsZero() {
				reset += ", as of " + x.AsOf.Local().Format("2006-01-02 15:04")
			}
			fmt.Fprintf(w, "%-12s %-24s %-7s %5.1f%% left, %s\n", id, x.Pool, x.Window, x.RemainingPct, reset)
		}
	}
}

// runLedger totals the run records (REQ-LED-001 to REQ-LED-006).
func runLedger(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("ledger", flag.ContinueOnError)
	runs := fs.String("runs", filepath.Join(".gumbo", "runs"), "directory of run records")
	since := fs.Duration("since", 0, "count only runs that started within this long before now, e.g. 168h")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var from time.Time
	if *since > 0 {
		from = time.Now().Add(-*since)
	}
	l, err := ledger.Load(*runs, from)
	if err != nil {
		return err
	}
	l.Print(w)
	return nil
}

// runHistory prints, or writes with --out, the page of dispatch pull requests
// (SPEC-gumbo-history), or with --json the dispatch feed of those pull requests (REQ-FED-010).
// It asks the forge only; it never reads run records (REQ-HIS-010).
func runHistory(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	out := fs.String("out", "", "write the page to this file and print only its path")
	asJSON := fs.Bool("json", false, "print the dispatch feed of the pull requests in place of the page")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("history: unexpected argument %q", fs.Arg(0))
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	return history.Run(context.Background(), history.Config{Repo: dir, Forge: history.GitHub{}, Out: *out, JSON: *asJSON, W: w})
}

// runFeed prints the dispatch feed of the repository's run folders (SPEC-gumbo-feed). It reads
// .gumbo/runs/ alone: it never asks the forge and changes no file (REQ-FED-008).
func runFeed(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("feed", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("feed: unexpected argument %q", fs.Arg(0))
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("feed: run it inside a git repository: %v", err)
	}
	repo := filepath.FromSlash(strings.TrimSpace(string(top)))
	f, err := feed.Local(filepath.Join(repo, ".gumbo", "runs"))
	if err != nil {
		return err
	}
	return feed.Write(w, f)
}

// runSetup plans the gumbo ruleset and safe settings for the current repository, or with
// --apply makes them (SPEC-gumbo-setup, SPEC-gumbo-setup-settings). Exit 0 planned or made, 1 the forge refused a change.
func runSetup(args []string, w io.Writer) (int, error) {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	apply := fs.Bool("apply", false, "make the planned changes (without it, setup only prints them)")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if fs.NArg() > 0 {
		return 0, fmt.Errorf("setup: unexpected argument %q", fs.Arg(0))
	}
	dir, err := os.Getwd()
	if err != nil {
		return 0, err
	}
	return setup.Run(context.Background(), setup.Config{Repo: dir, Forge: setup.GitHub{}, Apply: *apply, W: w})
}

// runClean lists, or with --apply removes, what merged and closed dispatches left behind
// (SPEC-gumbo-clean). Exit 0 ok, 1 an item couldn't be removed.
func runClean(args []string, w io.Writer) (int, error) {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	apply := fs.Bool("apply", false, "remove what's listed (without it, clean only lists)")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if fs.NArg() > 0 {
		return 0, fmt.Errorf("clean: unexpected argument %q", fs.Arg(0))
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return 0, fmt.Errorf("clean: run it inside a git repository: %v", err)
	}
	repo := filepath.FromSlash(strings.TrimSpace(string(top)))
	return clean.Run(context.Background(), clean.Config{Repo: repo, Forge: clean.GitHub{}, Apply: *apply, W: w})
}

// runStatusLine is Claude Code's status line command (REQ-BUD-006). It always prints a line;
// a failure to save goes to stderr, never into a broken status line.
func runStatusLine(in io.Reader, out io.Writer) error {
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	line, err := engine.StatusLine(data, time.Now())
	fmt.Fprintln(out, line)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gumbo statusline:", err)
	}
	return nil
}

// runChecks prints the project's checks and their lock hash, or with --run runs them as a
// dispatch does (SPEC-gumbo-checks). Exit 0 listed or all passed, 1 a check failed, 2 no checks.
func runChecks(args []string, w io.Writer) (int, error) {
	fs := flag.NewFlagSet("checks", flag.ContinueOnError)
	run := fs.Bool("run", false, "run every check in the repository's top level")
	realHome := fs.Bool("real-home", false, "run the checks with your own home folder and environment, not a home folder of their own without credential variables")
	locked := fs.String("locked", "", "with --run, the SHA-256 the check list must have; if it differs, no check runs and the exit status is 2")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if fs.NArg() > 0 {
		return 0, fmt.Errorf("checks: unexpected argument %q", fs.Arg(0))
	}
	dir, err := os.Getwd()
	if err != nil {
		return 0, err
	}
	return dispatch.Checks(context.Background(), dir, *run, *realHome, *locked, 0, w)
}

// runDispatch builds one spec on a fresh branch and reports where the evidence is
// (SPEC-gumbo-dispatch). Exit 0 ready, 1 not ready, 2 not started.
func runDispatch(args []string, w io.Writer) (int, error) {
	fs := flag.NewFlagSet("dispatch", flag.ContinueOnError)
	specPath := fs.String("spec", "", "the approved spec to build, relative to the repo")
	author := fs.String("author", "", "engine that builds: claude-code or antigravity")
	judge := fs.String("judge", "", "engine that reviews; must differ from --author")
	base := fs.String("base", "", "commit to branch from (default: the current commit)")
	maxMinutes := fs.Int("max-minutes", 30, "time limit for each author run")
	minRemaining := fs.Float64("min-remaining", 0, "don't start if any allowance window has less than this percentage left")
	model := fs.String("model", "", "author model (the engine's default otherwise)")
	pr := fs.Bool("pr", false, "when ready, push the branch, open a draft pull request and wait for CI")
	ciMinutes := fs.Int("ci-minutes", 30, "longest wait for CI after each push (with --pr)")
	ciIgnore := fs.String("ci-ignore", "", "CI checks to neither wait for nor judge by: exact names, comma-separated (with --pr)")
	realHome := fs.Bool("real-home", false, "run the checks with your own home folder and environment, not a home folder of their own without credential variables")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if *specPath == "" || *author == "" || *judge == "" {
		return 0, fmt.Errorf("dispatch: --spec, --author and --judge are required")
	}
	if *ciMinutes <= 0 {
		return 0, fmt.Errorf("dispatch: --ci-minutes must be above 0")
	}
	if *minRemaining < 0 || *minRemaining > 100 {
		return 0, fmt.Errorf("dispatch: --min-remaining must be between 0 and 100")
	}
	a, err := getEngine(*author)
	if err != nil {
		return 0, err
	}
	j, err := getEngine(*judge)
	if err != nil {
		return 0, err
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return 0, fmt.Errorf("dispatch: run it inside a git repository: %v", err)
	}
	repo := filepath.FromSlash(strings.TrimSpace(string(top)))
	spec := *specPath
	if abs, err := filepath.Abs(spec); err == nil {
		if rel, err := filepath.Rel(repo, abs); err == nil && !strings.HasPrefix(rel, "..") {
			spec = rel
		}
	}
	r, err := dispatch.Run(context.Background(), dispatch.Config{
		Repo: repo, SpecPath: filepath.ToSlash(spec), Author: a, Judge: j, Base: *base,
		MaxMinutes: *maxMinutes, MinRemaining: *minRemaining, Model: *model, Log: w,
		PR: *pr, Forge: dispatch.GitHub{}, CIMinutes: *ciMinutes, CIIgnore: dispatch.ParseCIIgnore(*ciIgnore),
		RealHome: *realHome,
	})
	if err != nil {
		return 0, err
	}
	for _, n := range r.Notices {
		fmt.Fprintln(w, "note:", n)
	}
	if r.Code == dispatch.NotStarted {
		fmt.Fprintln(w, "NOT STARTED:", r.Refused)
		return r.Code, nil
	}
	state := map[int]string{dispatch.Ready: "READY", dispatch.NotReady: "NOT READY"}[r.Code]
	fmt.Fprintf(w, "%s: branch %s (worktree %s)\nevidence: %s\n", state, r.Branch, filepath.ToSlash(r.Worktree), filepath.ToSlash(r.Evidence))
	if r.PR != "" {
		draft := " (draft)"
		if r.PRReady {
			draft = " (ready for review)"
		}
		fmt.Fprintf(w, "pull request: %s%s\n", r.PR, draft)
	}
	return r.Code, nil
}

// runIntake dispatches approved issues (SPEC-gumbo-intake).
func runIntake(args []string, w io.Writer) (int, error) {
	c, err := intakeConfig(args, w)
	if err != nil {
		return 0, err
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return 0, fmt.Errorf("intake: run it inside a git repository: %v", err)
	}
	c.Repo = filepath.FromSlash(strings.TrimSpace(string(top)))
	return intake.Run(context.Background(), c)
}

// intakeConfig reads intake's flags into its configuration, all but the repository.
func intakeConfig(args []string, w io.Writer) (intake.Config, error) {
	var none intake.Config
	fs := flag.NewFlagSet("intake", flag.ContinueOnError)
	author := fs.String("author", "", "engine that builds: claude-code or antigravity")
	judge := fs.String("judge", "", "engine that reviews; must differ from --author")
	label := fs.String("label", "approved", "the label that approves an issue")
	limit := fs.Int("limit", 1, "most issues to take, one at a time")
	maxMinutes := fs.Int("max-minutes", 30, "time limit for each author run")
	minRemaining := fs.Float64("min-remaining", 0, "don't start a dispatch if any allowance window has less than this percentage left")
	ciMinutes := fs.Int("ci-minutes", 30, "longest wait for CI after each push")
	ciIgnore := fs.String("ci-ignore", "", "CI checks each dispatch neither waits for nor judges by: exact names, comma-separated")
	model := fs.String("model", "", "author model (the engine's default otherwise)")
	realHome := fs.Bool("real-home", false, "run the checks with your own home folder and environment, not a home folder of their own without credential variables")
	if err := fs.Parse(args); err != nil {
		return none, err
	}
	if *author == "" || *judge == "" {
		return none, fmt.Errorf("intake: --author and --judge are required")
	}
	if *limit < 1 || *ciMinutes <= 0 || *minRemaining < 0 || *minRemaining > 100 {
		return none, fmt.Errorf("intake: --limit and --ci-minutes must be above 0, and --min-remaining between 0 and 100")
	}
	a, err := getEngine(*author)
	if err != nil {
		return none, err
	}
	j, err := getEngine(*judge)
	if err != nil {
		return none, err
	}
	return intake.Config{
		Label: *label, Limit: *limit, Tracker: intake.GitHub{}, Dispatch: dispatch.Run, Log: w,
		Forge: clean.GitHub{}, // REQ-CLN-007
		Template: dispatch.Config{
			Author: a, Judge: j, MaxMinutes: *maxMinutes, MinRemaining: *minRemaining, Model: *model,
			Forge: dispatch.GitHub{}, CIMinutes: *ciMinutes, CIIgnore: dispatch.ParseCIIgnore(*ciIgnore), Log: w, // REQ-CIG-004
			RealHome: *realHome, // REQ-CEN-005
		},
	}, nil
}
