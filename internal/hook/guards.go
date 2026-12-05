package hook

import (
	"regexp"
	"sort"
)

// A Guard inspects a neutral event and decides. Guards never see host dialects.
type Guard struct {
	Name        string
	Description string
	Kinds       []Kind // tool kinds the guard applies to; used to build matchers
	Check       func(*Event) Decision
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
		Kinds:       []Kind{Shell},
		Check: func(ev *Event) Decision {
			if ev.Kind == Shell && noVerify.MatchString(ev.Command) {
				return Decision{Deny: true, Reason: "Gumbo: --no-verify skips this repo's git hooks, which are part of its checks. " +
					"Run the command without --no-verify and fix whatever the hooks report."}
			}
			return Decision{}
		},
	})
}
