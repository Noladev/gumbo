package feed

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Noladev/gumbo/internal/dispatch"
)

// PublicPR is a dispatch pull request as the forge shows it to anyone: what gumbo history
// --json builds its feed from (REQ-FED-010).
type PublicPR struct {
	Number  int
	URL     string
	Head    string // head branch, such as gumbo/<dispatch id>
	Outcome string // open, merged or closed
	Body    string // the description: the dispatch's evidence, unless someone replaced it
}

var (
	dispatchID  = regexp.MustCompile(`^[0-9a-z]{8,64}$`)
	pubHead     = regexp.MustCompile(`^# Dispatch (\S+): `)
	pubChecksH  = regexp.MustCompile(`^\| Check \| Exit \| Seconds \|$`)
	pubReview   = regexp.MustCompile(`^Review by (\S+): \*\*(.*)\*\*$`)
	pubCIResult = map[string]bool{"passed": true, "failed": true, "no CI": true, "timed out": true}
)

// Public builds a feed from dispatch pull requests alone (REQ-FED-010): one dispatch per pull
// request, by pull request number, each with the steps its evidence shows, in the order the
// evidence shows them, and no times, since a description doesn't say when anything happened. A
// pull request whose dispatch id can't be read from its evidence or its branch is left out.
func Public(prs []PublicPR) *Feed {
	sorted := append([]PublicPR(nil), prs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Number < sorted[j].Number })
	f := &Feed{Schema: Schema, Source: SourcePullRequests, Dispatches: []Dispatch{}}
	for _, p := range sorted {
		if d, ok := publicDispatch(p); ok {
			f.Dispatches = append(f.Dispatches, d)
		}
	}
	return f
}

func publicDispatch(p PublicPR) (Dispatch, bool) {
	body := strings.ReplaceAll(p.Body, "\r\n", "\n")
	id := ""
	evident := false
	for _, line := range strings.Split(body, "\n") {
		if m := pubHead.FindStringSubmatch(strings.TrimRight(line, " \t")); m != nil {
			id, evident = m[1], true
			break
		}
	}
	if !dispatchID.MatchString(id) {
		id = strings.TrimPrefix(p.Head, "gumbo/")
	}
	if !dispatchID.MatchString(id) {
		return Dispatch{}, false
	}
	d := Dispatch{ID: id, Outcome: p.Outcome, Actors: []Actor{}, Steps: []Step{}}
	if p.Number > 0 || p.URL != "" {
		d.PullRequest = &PullRequest{Number: p.Number, URL: p.URL}
	}
	if !evident {
		return d, true // no evidence: only the outcome is known
	}
	ev := parseEvidence(body)
	d.Spec, d.Issue = ev.spec, ev.issue
	d.Actors, d.Steps = publicSteps(body, ev)
	return d, true
}

// publicSteps reads the evidence's attempts and CI sections in the order they appear, with the
// actors they name: each attempt's author and judge by run record, each CI job by its name
// (REQ-FED-006, REQ-FED-007).
func publicSteps(body string, ev *evidence) ([]Actor, []Step) {
	actors, steps := []Actor{}, []Step{}
	seenJob := map[string]bool{}
	var (
		cur      *evAttempt // the attempt being read
		checks   []Step     // its check steps
		verdict  *Step      // its verdict
		inChecks bool
		inReview bool
		ciPush   int
	)
	// flush ends the attempt being read: its author, checks, judge and verdict, in that order.
	flush := func() {
		if cur == nil {
			return
		}
		author, judge := "", ""
		if len(cur.records) > 0 {
			author = cur.records[0]
		}
		if len(cur.records) > 1 {
			judge = cur.records[1]
		}
		if author != "" {
			actors = append(actors, Actor{ID: AgentID(author), Kind: KindAgent, Role: "author", Engine: ev.author, Record: author, Attempt: cur.n})
		}
		if judge != "" {
			actors = append(actors, Actor{ID: AgentID(judge), Kind: KindAgent, Role: "judge", Engine: ev.judge, Record: judge, Attempt: cur.n})
		}
		base := Step{Attempt: cur.n, Task: cur.task, CIRound: cur.ciRound}
		s := base
		s.Kind, s.Actor = dispatch.EventAuthor, author
		steps = append(steps, s)
		for _, c := range checks {
			c.Actor = author
			steps = append(steps, c)
		}
		if verdict != nil || judge != "" {
			j := base
			j.Kind, j.Actor = dispatch.EventJudge, judge
			v := base
			v.Kind, v.Actor, v.Decision = dispatch.EventVerdict, judge, "none"
			if verdict != nil {
				v.Decision, v.Reasons = verdict.Decision, verdict.Reasons
			}
			steps = append(steps, j, v)
		}
		cur, checks, verdict, inChecks, inReview = nil, nil, nil, false, false
	}
	att := 0
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, " \t")
		switch {
		case evAttemptH.MatchString(line):
			flush()
			if att < len(ev.attempts) {
				cur = &ev.attempts[att]
			} else {
				cur = &evAttempt{}
			}
			att++
		case evCIHead.MatchString(line):
			flush()
			m := evCIHead.FindStringSubmatch(line)
			ciPush, _ = strconv.Atoi(m[1])
			if ciPush < 1 || ciPush > len(ev.ci) {
				ciPush = 0
				continue
			}
			w := ev.ci[ciPush-1]
			end := Step{Kind: dispatch.EventCIWaitEnd, Push: ciPush}
			if pubCIResult[w.outcome] {
				end.Outcome = w.outcome
			}
			for _, j := range w.jobs {
				end.Jobs = append(end.Jobs, Job{Name: j.name, Result: j.result, Actor: CheckID(j.name)})
				if !seenJob[j.name] {
					seenJob[j.name] = true
					actors = append(actors, Actor{ID: CheckID(j.name), Kind: KindCheck, Name: j.name})
				}
			}
			steps = append(steps, Step{Kind: dispatch.EventCIWaitStart, Push: ciPush}, end)
		case cur == nil:
		case pubChecksH.MatchString(line):
			inChecks = true
		case inChecks && strings.HasPrefix(line, "| ") && strings.HasSuffix(line, " |"):
			if c, ok := checkRow(line); ok {
				c.Check = len(checks) + 1
				c.Kind, c.Attempt, c.Task, c.CIRound = dispatch.EventCheck, cur.n, cur.task, cur.ciRound
				checks = append(checks, c)
			}
		case pubReview.MatchString(line):
			inChecks, inReview = false, true
			m := pubReview.FindStringSubmatch(line)
			verdict = &Step{Decision: "none"}
			if m[2] == "approve" || m[2] == "veto" {
				verdict.Decision = m[2]
			}
		case inReview && strings.HasPrefix(line, "- "):
			// A judge that gave no verdict has only its record's summary here, which is output
			// of the engine, not a reason.
			if verdict.Decision != "none" {
				verdict.Reasons = append(verdict.Reasons, strings.TrimPrefix(line, "- "))
			}
		case line == "":
			inChecks, inReview = false, false
		default:
			inReview = false
		}
	}
	flush()
	return actors, steps
}

// checkRow reads one row of an attempt's checks table: | `command` | exit | seconds |.
func checkRow(line string) (Step, bool) {
	inner := strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |")
	i := strings.LastIndex(inner, " | ")
	if i < 0 {
		return Step{}, false
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(inner[i+3:]), 64)
	if err != nil || secs < 0 {
		return Step{}, false
	}
	inner = inner[:i]
	i = strings.LastIndex(inner, " | ")
	if i < 0 {
		return Step{}, false
	}
	code, err := strconv.Atoi(strings.TrimSpace(inner[i+3:]))
	if err != nil {
		return Step{}, false
	}
	cmd := strings.ReplaceAll(strings.Trim(strings.TrimSpace(inner[:i]), "`"), `\|`, "|")
	if cmd == "" {
		return Step{}, false
	}
	return Step{Command: cmd, ExitCode: &code, Seconds: &secs}, true
}
