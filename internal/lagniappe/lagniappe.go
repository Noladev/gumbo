// Package lagniappe is Gumbo's scope judge. Lagniappe is the little something extra a
// Louisiana shop throws in; in software, the extra is where risk hides. The judge reads a spec
// (and optionally a diff) with a model from a different family than the one that wrote it, and
// vetoes anything beyond what was asked or anything a test couldn't check.
//
// It fails closed: an engine error, a timeout, a denied action, or an answer that isn't a valid
// verdict is no verdict. That is never a pass, and it isn't a veto either: the judge never judged.
package lagniappe

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Noladev/gumbo/internal/engine"
	"github.com/Noladev/gumbo/internal/record"
)

// Schema is the verdict every judge must return. Reasons are blocking problems; notes are
// suggestions that never block, so a judge can be thorough without making approval unreachable.
const Schema = `{"type":"object","additionalProperties":false,"required":["decision","reasons","notes"],"properties":{` +
	`"decision":{"enum":["approve","veto"]},` +
	`"reasons":{"type":"array","maxItems":10,"items":{"type":"string"}},` +
	`"notes":{"type":"array","maxItems":10,"items":{"type":"string"}}}}`

// Input is what to judge.
type Input struct {
	SpecPath string // shown to the judge and recorded
	Spec     string // the spec's text
	Diff     string // optional: judge this change against the spec
	Task     string // optional: the diff builds only this task of the spec
	Dir      string // the workspace being judged: the diff's changed files are read from it
	Model    string
	Timeout  time.Duration
	// MinRemaining, when above 0, refuses to start if any allowance window the engine reports
	// has less than this percentage left (REQ-BUD-004).
	MinRemaining float64
	// Exclude holds globs: files of the diff whose path matches one aren't judged (REQ-EXC-001).
	Exclude []string
	// Rulings are files of rulings made after the spec, in the order given (REQ-RUL-003).
	Rulings []Ruling
}

// Ruling is one rulings file: its path, shown to the judge and recorded, and its text.
type Ruling struct {
	Path string
	Text string
}

// Outcome is the judgement plus the run record that documents it.
type Outcome struct {
	Approved bool
	Reasons  []string // blocking problems
	Notes    []string // non-blocking suggestions
	Blocked  string   // why the run wasn't started (the budget guard, nothing left to judge), or ""
	Notices  []string // things the operator should know that aren't about the spec
	Record   *record.Record

	// NoVerdict is what stopped the judge from judging (an engine error, a timeout, a denied
	// action, an answer that isn't a verdict), or "". Such a run is never an approval, and it is
	// not a veto: its record carries no verdict.
	NoVerdict string
}

const specRubric = `You are the lagniappe check, a strict scope judge for a software spec.

The spec may use any format. Treat its stated goal (an intent, summary or problem statement) as
the scope, each statement of required behaviour as a requirement, and any examples or scenarios
as illustrations of the requirements.

Blocking problems. Veto if any is true, and give one reason per problem, naming the requirement or
section by its ID or heading:
- A requirement asks for more than the spec's stated goal describes (scope creep, gold-plating).
- A requirement can't be checked by a test: vague words such as "fast", "user-friendly",
  "robust", "appropriate", or no observable outcome.
- A requirement bundles two independent behaviours that should be separate requirements.
- Two requirements contradict each other, or a scenario contradicts a requirement.
- A requirement quietly makes a stack or vendor choice that no referenced decision covers.
- Something the spec's own text says it does is required nowhere (a promise in the stated goal
  with no requirement behind it).

Notes, which never block: adjacent features a reader might expect that are neither required
nor listed as out of scope, and wording that could be clearer. Put these in "notes".

Approve if there are no blocking problems, even with notes. Don't block on style or on
features listed as out of scope. Be specific and brief; at most 10 reasons and 10 notes.`

const diffRubric = `You are the lagniappe check, a strict scope judge for a code change.

The spec below is what was asked for. The diff is what was built.

Blocking problems. Veto if any is true, and give one reason per problem, naming the file and the
requirement:
- The diff adds behaviour no requirement asks for (features, options, refactors or dependencies
  beyond the spec). Small supporting code a requirement needs is fine.
- The diff builds something the spec lists as out of scope.
- The diff changes behaviour another requirement depends on without saying so.
- The diff deletes, skips or weakens a test, changes what a test or check expects so the work
  passes more easily, or changes the tooling, data or thresholds that decide whether checks pass,
  unless a requirement asks for that change. Adding tests for new behaviour is fine.

Notes, which never block: anything else worth the author's attention. Put these in "notes".

Approve if there are no blocking problems. Judge scope and what the checks can still catch, not
code style or correctness. Be
specific and brief; at most 10 reasons and 10 notes.`

// Prompt builds the judge's prompt.
func Prompt(in Input) string {
	var b strings.Builder
	if in.Diff == "" {
		b.WriteString(specRubric)
	} else {
		b.WriteString(diffRubric)
	}
	fmt.Fprintf(&b, "\n\n<spec path=%q>\n%s\n</spec>\n", in.SpecPath, strings.TrimSpace(in.Spec))
	writeRulings(&b, in.Rulings)
	if in.Task != "" {
		fmt.Fprintf(&b, "\n<task>\n%s\n</task>\n", strings.TrimSpace(in.Task))
		b.WriteString("\nThe diff builds only the task above, one slice of the spec. Judge it against that task: " +
			"requirements of other tasks being absent is expected, not a problem, and building them is scope creep.\n")
	}
	if in.Diff != "" {
		fmt.Fprintf(&b, "\n<diff>\n%s\n</diff>\n", strings.TrimSpace(in.Diff))
		writeFiles(&b, in.Dir, in.Diff)
		b.WriteString("\nYou can't run commands. The spec, the diff and the files given above are what you have " +
			"to judge with.\n")
	}
	b.WriteString("\nAnswer only with the JSON verdict.")
	return b.String()
}

// writeRulings gives the judge each rulings file after the spec, in the order given, marked as
// rulings made after the spec, with the rule that a ruling wins over the spec (REQ-RUL-001,
// REQ-RUL-002, REQ-RUL-003) and a later file over an earlier one (REQ-RUL-006).
func writeRulings(b *strings.Builder, rulings []Ruling) {
	if len(rulings) == 0 {
		return
	}
	for _, r := range rulings {
		fmt.Fprintf(b, "\n<rulings path=%q>\n%s\n</rulings>\n", r.Path, strings.TrimSpace(r.Text))
	}
	b.WriteString("\nThe rulings above were made after the spec was written, on questions it left open or got wrong. " +
		"Where a ruling and the spec disagree, the ruling wins, and a change a ruling allows is not scope creep.")
	if len(rulings) > 1 {
		b.WriteString(" Where two rulings files disagree, the later one wins.")
	}
	b.WriteString("\n")
}

// writeFiles puts the full text of each file the diff adds or changes, as it stands in dir,
// under its new path, and names a binary file instead of including it (REQ-JCX-001,
// REQ-JCX-002). The diff has already lost the files --exclude leaves out, so they are neither
// included nor named (REQ-JCX-003). A deleted file has no new path: the diff shows it whole.
func writeFiles(b *strings.Builder, dir, diff string) {
	seen := map[string]bool{}
	for _, s := range splitDiff(diff) {
		if !s.file || s.new == "" || seen[s.new] {
			continue
		}
		seen[s.new] = true
		if binary(s.text) {
			fmt.Fprintf(b, "\n<file path=%q binary=\"true\"/>\n", s.new)
			continue
		}
		rel := filepath.FromSlash(s.new)
		if !filepath.IsLocal(rel) {
			continue // a path outside the workspace isn't read
		}
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			fmt.Fprintf(b, "\n<file path=%q unreadable=\"true\"/>\n", s.new)
			continue
		}
		fmt.Fprintf(b, "\n<file path=%q>\n%s\n</file>\n", s.new, strings.TrimRight(string(data), "\r\n"))
	}
}

// binary reports whether a file's section of a diff marks the file as binary.
func binary(section string) bool {
	for _, l := range strings.Split(section, "\n") {
		if strings.HasPrefix(l, "Binary files ") || strings.HasPrefix(l, "GIT binary patch") {
			return true
		}
	}
	return false
}

type verdict struct {
	Decision string   `json:"decision"`
	Reasons  []string `json:"reasons"`
	Notes    []string `json:"notes"`
}

// parseVerdict accepts only a well-formed verdict; anything else is an error.
func parseVerdict(structured json.RawMessage, text string) (*verdict, error) {
	raw := []byte(structured)
	if len(raw) == 0 {
		raw = []byte(strings.TrimSpace(text))
	}
	var v verdict
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("answer isn't a verdict: %v", err)
	}
	switch v.Decision {
	case "approve":
		if len(v.Reasons) > 0 {
			return nil, errors.New("an approval can't list blocking reasons; notes go in \"notes\"")
		}
	case "veto":
		if len(v.Reasons) == 0 {
			return nil, errors.New("a veto must give at least one reason")
		}
	default:
		return nil, fmt.Errorf("decision %q is neither approve nor veto", v.Decision)
	}
	return &v, nil
}

// Judge runs the check with one engine and returns the outcome and its run record.
func Judge(ctx context.Context, eng engine.Engine, info engine.Info, in Input) Outcome {
	action := "spec-review"
	if in.Diff != "" {
		action = "diff-review"
	}
	rec := &record.Record{
		Schema: record.Schema, ID: NewID(time.Now()), Primitive: "lagniappe", Action: action,
		StartedAt: time.Now().UTC(),
		Engine:    record.Engine{ID: eng.ID(), Version: info.Version, Model: in.Model},
		Subject:   &record.Subject{Spec: in.SpecPath},
	}
	// Each rulings file's path and hash (REQ-RUL-005).
	for _, r := range in.Rulings {
		sum := sha256.Sum256([]byte(r.Text))
		rec.Subject.Rulings = append(rec.Subject.Rulings, record.RulingsFile{Path: r.Path, SHA256: hex.EncodeToString(sum[:])})
	}
	var notices []string
	// noVerdict ends a run the judge never judged: the cause is the summary, and the record
	// carries no verdict (REQ-NOV-001, REQ-NOV-002).
	noVerdict := func(status, cause string) Outcome {
		rec.EndedAt = time.Now().UTC()
		rec.Result = record.Result{Status: status, Summary: cause}
		return Outcome{NoVerdict: cause, Notices: notices, Record: rec}
	}
	finish := func(status, summary string, approved bool, reasons []string) Outcome {
		rec.EndedAt = time.Now().UTC()
		rec.Result = record.Result{Status: status, Summary: summary}
		d := "veto"
		if approved {
			d = "approve"
		}
		rec.Verdict = &record.Verdict{Decision: d, Reasons: reasons}
		return Outcome{Approved: approved, Reasons: reasons, Notices: notices, Record: rec}
	}

	// Leave the excluded files out, and say which in the record (REQ-EXC-001, REQ-EXC-005).
	if in.Diff != "" && len(in.Exclude) > 0 {
		kept, excluded, left := Exclude(in.Diff, in.Exclude)
		in.Diff = kept
		rec.Subject.Excluded = excluded
		if left == 0 && len(excluded) > 0 {
			// Nothing to judge, so the judge isn't started (REQ-EXC-006).
			why := "nothing left to judge: --exclude left out every file in the diff"
			rec.EndedAt = time.Now().UTC()
			rec.Result = record.Result{Status: "skipped", Summary: "not started: " + why}
			return Outcome{Blocked: why, Record: rec}
		}
	}

	if info.Problem != "" {
		return noVerdict("error", "the engine couldn't run: "+info.Problem)
	}

	// Budget before the run, and the guard (REQ-BUD-003, REQ-BUD-004, REQ-BUD-005).
	before, berr := eng.Budget(ctx)
	if in.MinRemaining > 0 {
		if berr != nil || before == nil {
			why := "the engine doesn't report it"
			if berr != nil {
				why = berr.Error()
			}
			notices = append(notices, fmt.Sprintf("couldn't check the budget (%s), so --min-remaining wasn't applied", why))
		} else if low := Low(before, in.MinRemaining); low != "" {
			out := finish("skipped", "not started: "+low, false, nil)
			rec.Verdict = nil
			out.Blocked = low
			out.Record.Budget = &record.Budget{Before: entries(before)}
			return out
		}
	}

	res, err := eng.Run(ctx, engine.Request{
		Prompt: Prompt(in), Dir: in.Dir, Mode: engine.ReadOnly,
		Schema: json.RawMessage(Schema), Model: in.Model, Timeout: in.Timeout,
	})
	if after, aerr := eng.Budget(ctx); berr == nil && aerr == nil && (before != nil || after != nil) {
		rec.Budget = &record.Budget{Before: entries(before), After: entries(after)}
	}
	if res != nil {
		rec.Usage = &record.Usage{DurationSeconds: res.Duration.Seconds(), Turns: res.Turns,
			InputTokens: res.InputTokens, OutputTokens: res.OutputTokens}
		if res.Model != "" {
			rec.Engine.Model = res.Model
		}
	}
	if res != nil && len(res.Denied) > 0 {
		// Name every denied action, whatever the engine's error says (REQ-NOV-004).
		return noVerdict("error", fmt.Sprintf("%v: %s", engine.ErrDenied, strings.Join(res.Denied, ", ")))
	}
	if err != nil {
		return noVerdict("error", err.Error())
	}
	if res == nil {
		return noVerdict("error", "the engine returned no result")
	}
	v, err := parseVerdict(res.Structured, res.Text)
	if err != nil {
		return noVerdict("invalid", err.Error())
	}
	var out Outcome
	if v.Decision == "approve" {
		out = finish("ok", fmt.Sprintf("approved; %d notes", len(v.Notes)), true, nil)
	} else {
		out = finish("vetoed", fmt.Sprintf("%d blocking reasons; %d notes", len(v.Reasons), len(v.Notes)), false, v.Reasons)
	}
	out.Notes = v.Notes
	return out
}

// Low names the first window with less than min percent left, or returns "" (REQ-BUD-004).
func Low(ws []engine.Window, min float64) string {
	for _, w := range ws {
		if w.RemainingPct < min {
			return fmt.Sprintf("%s %s window has %.0f%% left, below --min-remaining %g", w.Pool, w.Window, w.RemainingPct, min)
		}
	}
	return ""
}

// entries converts engine windows to run-record budget entries.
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

// NewID returns a run ID that sorts by time: base-36 milliseconds, zero-padded to a fixed
// width (good past the year 5000), then random digits.
func NewID(t time.Time) string {
	var r [4]byte
	_, _ = rand.Read(r[:])
	n := uint64(r[0])<<24 | uint64(r[1])<<16 | uint64(r[2])<<8 | uint64(r[3])
	ms := strconv.FormatInt(t.UnixMilli(), 36)
	rnd := strconv.FormatUint(n, 36)
	return strings.Repeat("0", 9-len(ms)) + ms + strings.Repeat("0", 7-len(rnd)) + rnd
}
