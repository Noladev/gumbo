package hook

import (
	"io"
	"regexp"
	"sort"
)

// A Guard inspects a neutral event and decides. Guards never see host dialects.
// A before-tool guard (Event PreToolUse) sets Check. An after-tool guard (Event
// PostToolUse) sets After, which takes the guard's arguments and returns a report for
// the agent, or "" for nothing to say.
type Guard struct {
	Name        string
	Description string
	Event       string
	Kinds       []Kind // tool kinds the guard applies to; used to build matchers
	Check       func(*Event) Decision
	After       func(ev *Event, args []string, stderr io.Writer) (string, error)
}

var guards = map[string]Guard{}

func register(g Guard) { guards[g.Name] = g }

// Lookup returns a registered guard.
func Lookup(name string) (Guard, bool) {
	g, ok := guards[name]
	return g, ok
}

// Names lists registered guards in a stable order.
func Names() []string {
	var names []string
	for n := range guards {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

var noVerify = regexp.MustCompile(`(^|[\s;&|])--no-verify($|[\s;&|"'])`)

func init() {
	register(Guard{
		Name:        "no-verify",
		Description: "Block shell commands that skip git hooks with --no-verify.",
		Event:       "PreToolUse",
		Kinds:       []Kind{Shell},
		Check: func(ev *Event) Decision {
			if ev.Kind == Shell && noVerify.MatchString(ev.Command) {
				return Decision{Deny: true, Reason: "Gumbo: --no-verify skips this repo's git hooks, which are part of its checks. " +
					"Run the command without --no-verify and fix whatever the hooks report."}
			}
			return Decision{}
		},
	})
	register(Guard{
		Name:        "check-after-edit",
		Description: "After a write or edit under the given paths, run the given check command and report a failure to the agent.",
		Event:       "PostToolUse",
		Kinds:       []Kind{Write, Edit},
		After:       checkAfterEdit,
	})
}
