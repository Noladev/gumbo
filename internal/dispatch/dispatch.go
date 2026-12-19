// Package dispatch turns one approved spec into a reviewed branch with receipts
// (SPEC-gumbo-dispatch): a fresh worktree, an author run, the project's own checks run by
// Gumbo, a review by a different engine, at most one retry, and an evidence file.
//
// The spec is passed through as text; the dispatcher never parses it (REQ-DSP-007).
package dispatch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/lagniappe"
	"github.com/Noladev/gumbo/internal/record"
)

// ChecksFile is where a project lists its checks, one shell command per line.
const ChecksFile = ".gumbo/checks"

// MaxAttempts is the first attempt plus one retry (REQ-DSP-013).
const MaxAttempts = 2

// noVerdict is the status of an attempt whose review ended without a verdict (REQ-NOV-005).
const noVerdict = "no verdict"

// Exit statuses (REQ-DSP-002 to REQ-DSP-004, REQ-DSP-016).
const (
	Ready      = 0
	NotReady   = 1
	NotStarted = 2
)

// Config is one dispatch.
type Config struct {
	Repo         string // the person's checkout (its top level)
	SpecPath     string // relative to Repo
	Author       engine.Engine
	Judge        engine.Engine
	Base         string // a commit-ish; "" means HEAD
	MaxMinutes   int    // author time limit; 0 means 30
	MinRemaining float64
	CheckTimeout time.Duration // per check; 0 means 10 minutes
	RealHome     bool          // run the checks with the person's own home folder (SPEC-gumbo-check-env)
	JudgeTimeout time.Duration // 0 means 10 minutes
	Model        string        // optional author model
	Log          io.Writer     // progress for the person; may be nil
	Gumbo        string        // the gumbo executable the author's guards run; "" means the running one

	// Pull requests (SPEC-gumbo-dispatch-pr).
	PR        bool
	PRBase    string // the branch the pull request goes into; "" means --base or the current branch
	Issue     int    // the issue this dispatch works, linked with "Closes #N" (SPEC-gumbo-intake)
	Forge     Forge
	CIMinutes int           // the longest wait for CI after a push; 0 means 30
	CIGrace   time.Duration // no check by then means no CI; 0 means 2 minutes
	CIPoll    time.Duration // 0 means 15 seconds
	CIIgnore  []string      // exact names of CI checks neither waited for nor judged by (SPEC-gumbo-ci-ignore)
}

// Attempt is one author run and what followed it.
type Attempt struct {
	N        int
	Status   string // approved, vetoed, no verdict, failed, invalid
	CIRound  int    // 0, or the CI round this attempt answered
	Task     string // the task this attempt built, when building by task
	Problem  string // why it failed, for the evidence and the retry prompt
	Checks   []record.CheckResult
	Outputs  []string // each check's output, parallel to Checks
	Reasons  []string // veto reasons
	Record   *record.Record
	JudgeRec *record.Record
}

// Result is a finished (or refused) dispatch.
type Result struct {
	Code     int
	Refused  string // why it didn't start, when Code is NotStarted
	RunID    string
	Base     string // the base commit
	Branch   string
	Worktree string
	RunDir   string
	Evidence string
	Hash     string
	Notices  []string
	Attempts []*Attempt
	PRBase   string // the branch a pull request goes into
	Tasks    []Task // the spec's tasks as listed when the dispatch started; nil without a tasks command
	PR       string // the pull request's URL
	PRReady  bool   // marked ready for review
	CI       []*CIWait

	// The before-tool guards active for the author, and where they came from (REQ-GRD-005).
	Guards      []string
	GuardSource string
	hooks       []engine.Hook // the guards the author's runs get in their settings

	events *events // events.jsonl in RunDir (SPEC-gumbo-feed)

	Guarded    []string // files the change touches that decide whether checks pass (SPEC-gumbo-test-guard)
	guardGlobs []string // the globs in .gumbo/guarded at the base
}

// Run performs a dispatch. An error means something broke in Gumbo or git, not that the
// work failed; a refusal or failed attempts come back in Result.
func Run(ctx context.Context, c Config) (_ *Result, err error) {
	if c.MaxMinutes <= 0 {
		c.MaxMinutes = 30
	}
	if c.CheckTimeout <= 0 {
		c.CheckTimeout = 10 * time.Minute
	}
	if c.JudgeTimeout <= 0 {
		c.JudgeTimeout = 10 * time.Minute
	}
	if c.Log == nil {
		c.Log = io.Discard
	}
	if c.CIMinutes <= 0 {
		c.CIMinutes = 30
	}
	if c.CIGrace <= 0 {
		c.CIGrace = 2 * time.Minute
	}
	if limit := time.Duration(c.CIMinutes) * time.Minute; c.CIGrace > limit {
		c.CIGrace = limit // a CI timeout under two minutes still lets CI pass
	}
	if c.CIPoll <= 0 {
		c.CIPoll = 15 * time.Second
	}
	r := &Result{}
	refuse := func(format string, args ...any) (*Result, error) {
		r.Code, r.Refused = NotStarted, fmt.Sprintf(format, args...)
		return r, nil
	}

	base := c.Base
	if base == "" {
		base = "HEAD"
	}
	sha, err := git(ctx, c.Repo, "rev-parse", "--verify", base+"^{commit}")
	if err != nil {
		return refuse("base %q isn't a commit in %s: %v", base, c.Repo, err)
	}
	r.Base = strings.TrimSpace(string(sha))

	// The checks, as they are at the base (REQ-DSP-001, REQ-DSP-002).
	raw, err := git(ctx, c.Repo, "show", r.Base+":"+ChecksFile)
	if err != nil {
		return refuse("no %s at the base: a dispatch needs the project's checks", ChecksFile)
	}
	checks := ParseChecks(raw)
	if len(checks) == 0 {
		return refuse("%s lists no command: a dispatch needs the project's checks", ChecksFile)
	}
	if c.Author.ID() == c.Judge.ID() {
		return refuse("author and judge are both %s: the review must come from a different engine", c.Author.ID())
	}
	spec, err := git(ctx, c.Repo, "show", r.Base+":"+filepath.ToSlash(c.SpecPath))
	if err != nil {
		return refuse("spec %s isn't committed at the base", c.SpecPath)
	}
	// The author runs the checks only through gumbo checks (REQ-ACK-004).
	if _, err := exec.LookPath("gumbo"); err != nil {
		return refuse("no gumbo executable on PATH: the author runs the checks through `gumbo` on PATH, as `gumbo checks --run --locked <SHA>`")
	}
	// The author's guards, before anything else runs (SPEC-gumbo-dispatch-guards).
	var why string
	if r.hooks, why = authorGuards(ctx, c, r); why != "" {
		return refuse("%s", why)
	}
	if c.PR {
		if r.PRBase, why = prSetup(ctx, c); why != "" {
			return refuse("%s", why)
		}
	}
	// The tasks command, as it is at the base (REQ-DTK-001).
	tasksCmd := ""
	if raw, err := git(ctx, c.Repo, "show", r.Base+":"+TasksFile); err == nil {
		if lines := ParseChecks(raw); len(lines) > 0 {
			tasksCmd = lines[0]
		}
	}

	// Allowance (REQ-DSP-004).
	if c.MinRemaining > 0 {
		for _, eng := range []engine.Engine{c.Author, c.Judge} {
			ws, err := eng.Budget(ctx)
			switch {
			case err != nil || ws == nil:
				r.Notices = append(r.Notices, fmt.Sprintf("couldn't check %s's budget, so --min-remaining wasn't applied to it", eng.ID()))
			case lagniappe.Low(ws, c.MinRemaining) != "":
				return refuse("%s: %s", eng.ID(), lagniappe.Low(ws, c.MinRemaining))
			}
		}
	}

	// Worktree, branch and lock (REQ-DSP-005, REQ-DSP-006).
	r.RunID = lagniappe.NewID(time.Now())
	r.Branch = "gumbo/" + r.RunID
	gumboDir := filepath.Join(c.Repo, ".gumbo")
	if err := ignoreSelf(gumboDir); err != nil {
		return nil, err
	}
	r.Worktree = filepath.Join(gumboDir, "worktrees", r.RunID)
	r.RunDir = filepath.Join(gumboDir, "runs", r.RunID)
	if err := os.MkdirAll(r.RunDir, 0o755); err != nil {
		return nil, err
	}
	// Events from here on, ending with how the dispatch ended (REQ-FED-001). A refusal after this
	// point removes the run folder, and with it any end to record.
	r.events = newEvents(r.RunDir, r.RunID, c.Log)
	r.events.emit(Event{Kind: EventStarted, Spec: filepath.ToSlash(c.SpecPath), Issue: c.Issue})
	defer func() {
		if r.RunDir == "" {
			return
		}
		outcome := map[int]string{Ready: "ready", NotReady: "not ready"}[r.Code]
		if err != nil {
			outcome = "error"
		}
		r.events.emit(Event{Kind: EventEnded, Outcome: outcome})
	}()
	if _, err := git(ctx, c.Repo, "worktree", "add", "-b", r.Branch, r.Worktree, r.Base); err != nil {
		return nil, fmt.Errorf("creating the worktree: %w", err)
	}
	r.Hash = Hash(raw)
	// The guarded files, as they are at the base (REQ-TGD-001, REQ-TGD-009).
	if globs, ok := readGuard(ctx, c.Repo, r.Base); ok {
		r.guardGlobs = globs
	} else {
		r.Notices = append(r.Notices, "no "+GuardFile+" at the base, so only files under .gumbo/ were guarded")
	}
	fmt.Fprintf(c.Log, "dispatch %s: branch %s in %s, %d checks locked (%s)\n", r.RunID, r.Branch, r.Worktree, len(checks), r.Hash[:12])

	// Tasks (REQ-DTK-002 to REQ-DTK-005). Without any, the whole spec is one unit of work.
	units := []*Task{nil}
	if tasksCmd != "" {
		list, err := listTasks(ctx, r.Worktree, tasksCmd, c.SpecPath, c.CheckTimeout)
		if err != nil {
			removeRun(ctx, c.Repo, r)
			return refuse("the tasks command in %s failed: %v", TasksFile, err)
		}
		r.Tasks = list
		if len(list) > 0 {
			units = nil
			for i := range list {
				if !list[i].Done {
					units = append(units, &list[i])
				}
			}
			if len(units) == 0 {
				removeRun(ctx, c.Repo, r)
				return refuse("every task of %s is already done", c.SpecPath)
			}
			ids := make([]string, len(units))
			for i, u := range units {
				ids[i] = u.ID
			}
			r.events.emit(Event{Kind: EventTasks, Tasks: ids})
			fmt.Fprintf(c.Log, "%d of %d tasks to build\n", len(units), len(list))
		}
	}

	// Each unit in order, each on top of the one before (REQ-DTK-006, REQ-DTK-008, REQ-DTK-011).
	for _, task := range units {
		head, err := git(ctx, r.Worktree, "rev-parse", "HEAD")
		if err != nil {
			return nil, err
		}
		u := unit{task: task, base: strings.TrimSpace(string(head)), cmd: tasksCmd}
		feedback := ""
		var a *Attempt
		for n := 1; n <= MaxAttempts; n++ {
			a = attempt(ctx, c, r, len(r.Attempts)+1, string(spec), checks, feedback, u)
			r.Attempts = append(r.Attempts, a)
			if err := saveRecords(r.RunDir, a); err != nil {
				return nil, err
			}
			fmt.Fprintf(c.Log, "attempt %d%s: %s %s\n", a.N, u.label(), a.Status, a.Problem)
			if a.Status == "approved" || a.Status == "invalid" {
				break
			}
			feedback = retryFeedback(a)
		}
		if a.Status != "approved" {
			break
		}
	}

	r.Code = NotReady
	if last := r.Attempts[len(r.Attempts)-1]; last.Status == "approved" {
		r.Code = Ready
		// A change to what decides passing goes to a person (REQ-TGD-002 to REQ-TGD-004).
		if !guardOK(ctx, r) {
			r.Code = NotReady
			fmt.Fprintf(c.Log, "the change touches guarded files, so a person needs to review it: %s\n", strings.Join(r.Guarded, ", "))
		}
	}
	r.Evidence = filepath.Join(r.RunDir, "evidence.md")
	if c.PR && (r.Code == Ready || len(r.Guarded) > 0) {
		code, err := publish(ctx, c, r, string(spec), checks)
		if err != nil {
			return nil, err
		}
		r.Code = code
	}
	if err := writeEvidence(c, r); err != nil {
		return nil, err
	}
	if r.PR != "" {
		// The description always ends as the final evidence (REQ-DPR-012).
		if err := c.Forge.SetBody(ctx, r.Worktree, r.PR, r.Evidence); err != nil {
			fmt.Fprintf(c.Log, "note: updating the pull request's description failed: %v\n", err)
		}
	}
	return r, nil
}

func saveRecords(dir string, a *Attempt) error {
	for _, rec := range []*record.Record{a.Record, a.JudgeRec} {
		if rec != nil {
			if err := writeRecord(dir, rec); err != nil {
				return err
			}
		}
	}
	return nil
}

// unit is what one attempt builds: the whole spec (task nil) or one task, on top of base.
type unit struct {
	task    *Task
	base    string // the commit the unit started from; the judge sees the change since it
	cmd     string // the tasks command
	ciRound int    // the CI round this unit answers, or 0
}

func (u unit) label() string {
	if u.task == nil {
		return ""
	}
	return " (" + u.task.ID + ")"
}

func (u unit) prompt() string {
	if u.task == nil {
		return ""
	}
	return u.task.Prompt
}

func attempt(ctx context.Context, c Config, r *Result, n int, spec string, checks []string, feedback string, u unit) *Attempt {
	a := &Attempt{N: n, CIRound: u.ciRound}
	rec := &record.Record{
		Schema: record.Schema, ID: lagniappe.NewID(time.Now()), Primitive: "dispatch", Action: "author",
		StartedAt: time.Now().UTC(),
		Engine:    record.Engine{ID: c.Author.ID(), Model: c.Model},
		Subject:   &record.Subject{Spec: filepath.ToSlash(c.SpecPath), Ref: r.Branch},
	}
	if u.task != nil {
		a.Task, rec.Subject.Task = u.task.ID, u.task.ID // REQ-DTK-012
	}
	a.Record = rec
	// Each of this attempt's events carries its attempt, task and CI round (REQ-FED-001).
	event := func(e Event) {
		e.Attempt, e.Task, e.CIRound = n, a.Task, u.ciRound
		r.events.emit(e)
	}
	finish := func(status, problem string) *Attempt {
		a.Status, a.Problem = status, problem
		rec.EndedAt = time.Now().UTC()
		// A review with no verdict is an error in the run, not a verdict on the work.
		recStatus := map[string]string{"approved": "ok", "vetoed": "vetoed", noVerdict: "error", "failed": "failed", "invalid": "invalid"}[status]
		summary := problem
		if summary == "" {
			summary = status
		}
		rec.Result = record.Result{Status: recStatus, Summary: summary}
		return a
	}

	// Author run (REQ-DSP-007, REQ-DSP-008).
	before, berr := c.Author.Budget(ctx)
	event(Event{Kind: EventAuthor, Record: rec.ID, Engine: c.Author.ID()})
	// The author's one command runs the locked checks the way Gumbo does (REQ-ACK-002, REQ-ACK-003).
	run := AuthorCommand(r.Hash, c.RealHome)
	res, runErr := c.Author.Run(ctx, engine.Request{
		Prompt: AuthorPrompt(c.SpecPath, spec, checks, run, u.prompt(), feedback), Dir: r.Worktree, Mode: engine.Edit,
		AllowCommands: []string{run}, Model: c.Model, Timeout: time.Duration(c.MaxMinutes) * time.Minute, Hooks: r.hooks, // every author run, CI rounds too
	})
	if after, aerr := c.Author.Budget(ctx); berr == nil && aerr == nil && (before != nil || after != nil) {
		rec.Budget = &record.Budget{Before: entries(before), After: entries(after)}
	}
	if res != nil {
		rec.Usage = &record.Usage{DurationSeconds: res.Duration.Seconds(), Turns: res.Turns, InputTokens: res.InputTokens, OutputTokens: res.OutputTokens}
		if res.Model != "" {
			rec.Engine.Model = res.Model
		}
		rec.Engine.Version = res.Version
	}

	// Commit what the author left (REQ-DSP-010).
	commitErr := commit(ctx, r.Worktree, fmt.Sprintf("gumbo dispatch %s, attempt %d\n\nSpec: %s", r.RunID, n, filepath.ToSlash(c.SpecPath)))

	// Locked checks (REQ-DSP-009).
	now, _ := os.ReadFile(filepath.Join(r.Worktree, filepath.FromSlash(ChecksFile)))
	if Hash(now) != r.Hash {
		rec.Checks = &record.Checks{Hash: r.Hash, Home: homeName(c.RealHome), Results: []record.CheckResult{}}
		return finish("invalid", ChecksFile+" changed during the run, so its results can't be trusted")
	}

	// Gumbo runs the checks itself (REQ-DSP-011).
	allPass := true
	for i, line := range checks {
		event(Event{Kind: EventCheck, Check: i + 1, Command: line})
		res, out := runCheck(ctx, r.Worktree, line, c.CheckTimeout, c.RealHome)
		a.Checks = append(a.Checks, res)
		a.Outputs = append(a.Outputs, out)
		allPass = allPass && res.ExitCode == 0
	}
	rec.Checks = &record.Checks{Hash: r.Hash, Home: homeName(c.RealHome), Results: a.Checks} // REQ-CEN-006

	switch {
	case runErr != nil:
		return finish("failed", "the author run failed: "+runErr.Error())
	case commitErr != nil:
		return finish("failed", "committing the author's changes failed: "+commitErr.Error())
	case !allPass:
		return finish("failed", "a check failed")
	}
	if u.task != nil {
		if err := taskDone(ctx, r.Worktree, u.cmd, c.SpecPath, u.task.ID, c.CheckTimeout); err != nil {
			return finish("failed", err.Error()) // REQ-DTK-009
		}
	}

	// Review of this unit's change (REQ-DSP-012, REQ-DTK-010).
	since := r.Base
	if u.base != "" {
		since = u.base
	}
	diff, err := git(ctx, r.Worktree, "diff", since+"..HEAD")
	if err != nil {
		return finish("failed", "couldn't diff the branch: "+err.Error())
	}
	if len(bytes.TrimSpace(diff)) == 0 {
		return finish("failed", "the author changed nothing")
	}
	event(Event{Kind: EventJudge, Engine: c.Judge.ID()})
	out := lagniappe.Judge(ctx, c.Judge, c.Judge.Describe(ctx), lagniappe.Input{
		SpecPath: filepath.ToSlash(c.SpecPath), Spec: spec, Task: u.prompt(), Diff: string(diff), Dir: r.Worktree, Timeout: c.JudgeTimeout,
	})
	a.JudgeRec = out.Record
	a.JudgeRec.Subject.Ref, a.JudgeRec.Subject.Task = r.Branch, a.Task
	rec.Links = append(rec.Links, out.Record.ID)
	rec.Verdict = out.Record.Verdict
	decision := decisionNoVerdict
	if out.Record.Verdict != nil {
		decision = out.Record.Verdict.Decision
	}
	event(Event{Kind: EventVerdict, Record: out.Record.ID, Engine: c.Judge.ID(), Decision: decision})
	if out.Approved {
		return finish("approved", "")
	}
	if out.NoVerdict != "" {
		// The judge never judged: not a veto (REQ-NOV-005).
		return finish(noVerdict, fmt.Sprintf("%s gave no verdict: %s", c.Judge.ID(), out.NoVerdict))
	}
	a.Reasons = out.Reasons
	return finish("vetoed", fmt.Sprintf("%s vetoed: %d reasons", c.Judge.ID(), len(out.Reasons)))
}

// ParseChecks reads one command per line, skipping blanks and # comments (REQ-DSP-001).
func ParseChecks(b []byte) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// Hash is the lock on the check list: SHA-256 of the file with line endings normalized, so
// a Windows checkout with autocrlf doesn't count as a change (REQ-DSP-006).
func Hash(b []byte) string {
	sum := sha256.Sum256(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

// AuthorCommand is the one command the author may run: the locked checks, run the way a
// dispatch runs them, refused if the check list changed (REQ-ACK-002).
func AuthorCommand(hash string, realHome bool) string {
	cmd := "gumbo checks --run --locked " + hash
	if realHome {
		cmd += " --real-home"
	}
	return cmd
}

// AuthorPrompt is what the author engine is asked to do. run is the one command it may run, which
// runs the checks; the check lines are listed for information (REQ-ACK-003).
func AuthorPrompt(specPath, spec string, checks []string, run, task, feedback string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `Build what this spec asks for, in this repository. You are in a git worktree made for this run.

Rules:
- Change code, tests and docs as the spec requires, and nothing it doesn't ask for.
- The only command you may run is this one, and no other:
    %s
  It runs these checks, which must pass when you finish (listed for information; don't run them
  one by one):
`, run)
	for _, c := range checks {
		fmt.Fprintf(&b, "    %s\n", c)
	}
	fmt.Fprintf(&b, `- Don't edit %s: it is locked, and changing it voids the run.
- Don't commit, push or switch branches. Gumbo commits your changes, runs the checks itself and has
  another engine review the change against the spec.
- End with a short summary of what you changed.

The spec is %s. Its text:

<spec>
%s
</spec>
`, ChecksFile, filepath.ToSlash(specPath), spec)
	if task != "" {
		b.WriteString("\nBuild only this task of the spec now:\n\n")
		b.WriteString(task)
		if !strings.HasSuffix(task, "\n") {
			b.WriteString("\n")
		}
	}
	if feedback != "" {
		fmt.Fprintf(&b, "\n%s", feedback)
	}
	return b.String()
}

const maxOutput = 4000

func retryFeedback(a *Attempt) string {
	var b strings.Builder
	b.WriteString("This is your second and last attempt. Your first attempt is already committed on this branch. What went wrong:\n\n")
	b.WriteString(a.Problem + "\n")
	for i, res := range a.Checks {
		if res.ExitCode != 0 {
			out := a.Outputs[i]
			if len(out) > maxOutput {
				out = out[:maxOutput] + "\n[output cut]"
			}
			fmt.Fprintf(&b, "\nCheck `%s` failed (exit status %d):\n%s\n", res.Command, res.ExitCode, out)
		}
	}
	if len(a.Reasons) > 0 {
		b.WriteString("\nThe reviewer's blocking reasons:\n")
		for _, r := range a.Reasons {
			fmt.Fprintf(&b, "- %s\n", r)
		}
	}
	return b.String()
}

// output is a command's stdout and stderr, kept apart.
type output struct{ stdout, stderr string }

// runCheck runs one check line in the platform's shell, with stdout and stderr together. Without
// realHome the check gets a home folder of its own and no credential variables, and the folder is
// removed when the check ends, however it ends (SPEC-gumbo-check-env).
func runCheck(ctx context.Context, dir, line string, limit time.Duration, realHome bool) (record.CheckResult, string) {
	env, cleanup, err := checkEnv(ctx, realHome)
	if err != nil {
		return record.CheckResult{Command: line, ExitCode: -1}, "[gumbo: couldn't make a home folder for the check: " + err.Error() + "]"
	}
	defer cleanup()
	return runShellTo(ctx, dir, line, limit, nil, env)
}

// runCheckOutput runs a line like runCheck but keeps stdout apart from stderr.
func runCheckOutput(ctx context.Context, dir, line string, limit time.Duration) (record.CheckResult, output) {
	var stderr bytes.Buffer
	res, out := runShellTo(ctx, dir, line, limit, &stderr, engine.CleanEnv(os.Environ()))
	return res, output{stdout: out, stderr: stderr.String()}
}

// runShellTo runs line with env; with stderr nil, stderr joins stdout.
func runShellTo(ctx context.Context, dir, line string, limit time.Duration, stderr io.Writer, env []string) (record.CheckResult, string) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := shellCommand(ctx, line)
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = 5 * time.Second
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if stderr != nil {
		cmd.Stderr = stderr
	}
	start := time.Now()
	err := cmd.Run()
	out := buf.Bytes()
	res := record.CheckResult{Command: line, DurationSeconds: time.Since(start).Seconds()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case ctx.Err() != nil:
		res.ExitCode = -1
		out = append(out, []byte(fmt.Sprintf("\n[gumbo: stopped after %s]", limit))...)
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	default:
		res.ExitCode = -1
		out = append(out, []byte("\n[gumbo: couldn't run: "+err.Error()+"]")...)
	}
	return res, strings.TrimSpace(string(out))
}

// commit records everything in the worktree, with the person's git identity or Gumbo's.
func commit(ctx context.Context, dir, msg string) error {
	if _, err := git(ctx, dir, "add", "-A"); err != nil {
		return err
	}
	if _, err := git(ctx, dir, "diff", "--cached", "--quiet"); err == nil {
		return nil // nothing to commit
	}
	args := []string{}
	if name, _ := git(ctx, dir, "config", "user.name"); len(bytes.TrimSpace(name)) == 0 {
		args = append(args, "-c", "user.name=Gumbo")
	}
	if email, _ := git(ctx, dir, "config", "user.email"); len(bytes.TrimSpace(email)) == 0 {
		args = append(args, "-c", "user.email=gumbo@localhost")
	}
	_, err := git(ctx, dir, append(args, "commit", "-q", "-m", msg)...)
	return err
}

func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// ignoreSelf keeps .gumbo out of the person's git status without touching their files.
func ignoreSelf(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, ".gitignore")
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return nil // an ignore file that can't be read is left as it is
	}
	if err == nil {
		// An ignore file from before the guard: let projects commit the guard list (REQ-TGD-010).
		// Git goes by the last pattern that matches, so the exception counts only after /*.
		except, all := -1, -1
		for i, line := range strings.Split(string(b), "\n") {
			switch strings.TrimSpace(line) {
			case "!/guarded":
				except = i
			case "/*":
				all = i
			}
		}
		if except > all {
			return nil
		}
		if len(b) > 0 && b[len(b)-1] != '\n' {
			b = append(b, '\n')
		}
		return os.WriteFile(p, append(b, "!/guarded\n"...), 0o644)
	}
	// Everything here but the checks list, tasks command and guard list, which projects commit.
	return os.WriteFile(p, []byte("# Gumbo's working files: worktrees and run records.\n/*\n!/checks\n!/tasks\n!/guarded\n"), 0o644)
}

func writeRecord(dir string, rec *record.Record) error {
	if err := rec.Validate(); err != nil {
		return fmt.Errorf("dispatch built an invalid run record: %w", err)
	}
	b, _ := json.MarshalIndent(rec, "", "  ")
	return os.WriteFile(filepath.Join(dir, rec.ID+".json"), append(b, '\n'), 0o644)
}

func entries(ws []engine.Window) []record.BudgetEntry {
	var out []record.BudgetEntry
	for _, w := range ws {
		pct := w.RemainingPct
		e := record.BudgetEntry{Pool: w.Pool, Window: w.Window, RemainingPct: &pct}
		if !w.ResetsAt.IsZero() {
			t := w.ResetsAt.UTC()
			e.ResetsAt = &t
		}
		out = append(out, e)
	}
	return out
}

// Evidence is the dispatch's evidence file: what a reviewer of the eventual pull request
// needs, all from what Gumbo saw itself (REQ-DSP-015).
func Evidence(c Config, r *Result) string {
	var b strings.Builder
	state := "NOT READY"
	switch {
	case len(r.Guarded) > 0 && r.PR != "":
		state = "NEEDS A PERSON, pull request stays a draft"
	case len(r.Guarded) > 0:
		state = "NEEDS A PERSON"
	case r.PRReady:
		state = "READY, pull request ready for review"
	case r.Code == Ready && r.PR == "":
		state = "READY for a pull request"
	case r.Code == Ready:
		state = "READY, waiting for CI"
	}
	fmt.Fprintf(&b, "# Dispatch %s: %s\n\n", r.RunID, state)
	// Relative to the repository: the evidence becomes a pull request's description, which must
	// not carry the person's local paths.
	wt, err := filepath.Rel(c.Repo, r.Worktree)
	if err != nil {
		wt = filepath.Join(".gumbo", "worktrees", r.RunID)
	}
	fmt.Fprintf(&b, "- Spec: `%s`\n- Base: `%s`\n- Branch: `%s`\n- Worktree: `%s`\n", filepath.ToSlash(c.SpecPath), r.Base, r.Branch, filepath.ToSlash(wt))
	fmt.Fprintf(&b, "- Author: %s; judge: %s\n- Checks locked: `%s` (SHA-256 `%s`)\n", c.Author.ID(), c.Judge.ID(), ChecksFile, r.Hash)
	b.WriteString(guardsLine(r))
	if r.PR != "" {
		fmt.Fprintf(&b, "- Pull request: %s into `%s`\n", r.PR, r.PRBase)
	}
	if c.Issue > 0 {
		// GitHub closes the issue when the pull request merges (REQ-INT-008).
		fmt.Fprintf(&b, "- Closes #%d\n", c.Issue)
	}
	for _, n := range r.Notices {
		fmt.Fprintf(&b, "- Note: %s\n", n)
	}
	if len(r.Guarded) > 0 {
		// REQ-TGD-005.
		fmt.Fprintf(&b, "\n## A person needs to review this change\n\nIt touches files that decide whether the checks pass (those `%s` lists, and anything under `.gumbo/`), so passing checks don't count as ready:\n\n", GuardFile)
		for _, f := range r.Guarded {
			fmt.Fprintf(&b, "- `%s`\n", f)
		}
	}
	for _, a := range r.Attempts {
		if a.CIRound > 0 {
			fmt.Fprintf(&b, "\n## Attempt %d (CI round %d): %s\n\n", a.N, a.CIRound, a.Status)
		} else if a.Task != "" {
			fmt.Fprintf(&b, "\n## Attempt %d (%s): %s\n\n", a.N, a.Task, a.Status)
		} else {
			fmt.Fprintf(&b, "\n## Attempt %d: %s\n\n", a.N, a.Status)
		}
		if a.Problem != "" {
			fmt.Fprintf(&b, "%s\n\n", a.Problem)
		}
		if len(a.Checks) > 0 {
			b.WriteString("| Check | Exit | Seconds |\n|---|---|---|\n")
			for _, ch := range a.Checks {
				fmt.Fprintf(&b, "| `%s` | %d | %.1f |\n", strings.ReplaceAll(ch.Command, "|", `\|`), ch.ExitCode, ch.DurationSeconds)
			}
			b.WriteString("\n")
		}
		if a.JudgeRec != nil && a.JudgeRec.Verdict != nil {
			fmt.Fprintf(&b, "Review by %s: **%s**\n", c.Judge.ID(), a.JudgeRec.Verdict.Decision)
			for _, reason := range a.JudgeRec.Verdict.Reasons {
				fmt.Fprintf(&b, "- %s\n", reason)
			}
			b.WriteString("\n")
		} else if a.JudgeRec != nil && a.Status == noVerdict {
			// The judge never judged; its record's summary is the cause (REQ-NOV-005).
			fmt.Fprintf(&b, "Review by %s: **%s**\n- %s\n\n", c.Judge.ID(), noVerdict, a.JudgeRec.Result.Summary)
		}
		fmt.Fprintf(&b, "Run records:`%s.json`", a.Record.ID)
		if a.JudgeRec != nil {
			fmt.Fprintf(&b, ", `%s.json`", a.JudgeRec.ID)
		}
		b.WriteString("\n")
	}
	for i, w := range r.CI {
		fmt.Fprintf(&b, "\n## CI after push %d: %s\n\n", i+1, w.Outcome)
		if w.Note != "" {
			fmt.Fprintf(&b, "%s\n\n", w.Note)
		}
		if len(w.Checks) > 0 {
			b.WriteString("| CI check | Result |\n|---|---|\n")
			for _, ch := range w.Checks {
				name := strings.ReplaceAll(ch.Name, "|", `\|`)
				if ch.Link != "" {
					name = "[" + name + "](" + ch.Link + ")"
				}
				fmt.Fprintf(&b, "| %s | %s |\n", name, ch.Bucket)
			}
		}
	}
	return b.String()
}
