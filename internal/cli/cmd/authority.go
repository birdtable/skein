package cmd

// Who may start, stop or park whom (operator, 2026-10-22): leads
// manage their own agents. An agent may act on itself and on the agents
// under it, its reports_to descendants; a top agent, one with no
// reports_to, and a person may act on anyone. The caller is
// SKEIN_AGENT, which skein sets in every session it starts; without it, the
// caller is a person. Anything else is refused, naming who may.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// mayAct refuses, when the caller may not verb every one of
// targets, and is 0 when it may.
func mayAct(ctx context.Context, fl *crew, verb string, targets ...string) int {
	project, who, err := asker(ctx)
	if err != nil {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(err.Error())))
	}
	if why := authority(fl, project, who, verb, targets); why != "" {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(why)))
	}
	return 0
}

// refuseFlagForAgent refuses, a flag that is a person's to give:
// an agent (SKEIN_AGENT set) may not lift a limit for itself or for another,
// nor may a caller skein can't tell. It is 0 for a person.
func refuseFlagForAgent(ctx context.Context, flag string) int {
	_, who, err := asker(ctx)
	if err != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused(err.Error())))
	}
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s is a person's to give, and %s is an agent: ask a person to run it", flag, who))))
	}
	return 0
}

// openFleetOn is startFleet, then --account's refusal of a label that matches
// no home.
func openFleetOn(ctx context.Context, file, asked string) (*crew, int) {
	fl, code := startFleet(ctx, file)
	if fl == nil {
		return nil, code
	}
	if code := accountFor(ctx, fl, asked); code != 0 {
		return nil, code
	}
	return fl, 0
}

// personsFlags refuses, the flags only a person gives, from an
// agent: --past-limit and --account.
func personsFlags(ctx context.Context, pastLimit bool, account string) int {
	if code := pastLimitFor(ctx, pastLimit); code != 0 {
		return code
	}
	return accountAsked(ctx, account)
}

// accountFor refuses --account, ending refused, from an agent or for a label that
// matches no home; asked is "" for no flag. The words of the second
// are account.Match's.
func accountFor(ctx context.Context, fl *crew, asked string) int {
	if asked == "" {
		return 0
	}
	if code := refuseFlagForAgent(ctx, "--account"); code != 0 {
		return code
	}
	if _, err := fl.found.Account(asked); err != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("--account %s: %s", asked, account.Pathless(err)))))
	}
	return 0
}

// authority is why caller, an agent of project, may not verb targets: ""
// when it may.
func authority(fl *crew, project, caller, verb string, targets []string) string {
	if caller == "" {
		return ""
	}
	if verb == names.VerbPark {
		verb = pauseVerb
	}
	parent := parents(fl)
	if project != "" && project != fl.Roster.Project {
		return fmt.Sprintf("%s is %s's agent, not %s's. Here only %s's top agent (one with no reports_to) or a person may %s.\nThis ran in %s's session (SKEIN_AGENT=%s), so skein can't tell a person from %s: run it from a terminal outside any agent session.", caller, project, fl.Roster.Project, fl.Roster.Project, verb, caller, caller, caller)
	}
	if top(parent, caller) {
		return ""
	}
	for _, t := range targets {
		if t == caller || under(parent, t, caller) {
			continue
		}
		return fmt.Sprintf("%s may %s only itself and the agents under it, and %s is not one: %s may %s it",
			caller, verb, t, mayList(parent, t), verb)
	}
	return ""
}

// keepToTree has fl's fleet start or fleet stop, verb, act for its caller on
// fl.tree: every agent, for a person and a top agent, and for another
// agent itself and the agents under it, which note says. An agent of another
// project is refused, as mayAct refuses it. It guards against a mistake and is
// no boundary: SKEIN_AGENT is the session's to set.
func keepToTree(ctx context.Context, fl *crew, verb string) (note string, code int) {
	project, who, err := asker(ctx)
	if err != nil {
		return "", ending.As(ending.Refused, ui.End(ui.Refused(err.Error())))
	}
	if why := authority(fl, project, who, verb, nil); why != "" {
		return "", ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	if who == "" || top(parents(fl), who) {
		return "", 0
	}
	// the parents are read as it is asked: an instance's is known once fl is read
	fl.tree = askedFor{who: who + " and the agents under it", was: "were", of: func(name string) bool {
		return name == who || under(parents(fl), name, who)
	}}
	return "only " + fl.tree.who + ": an agent's fleet " + verb + " acts on its own tree", 0
}

// parents is every agent's parent: the roster's, and the instances' a read
// found.
func parents(fl *crew) map[string]string {
	out := map[string]string{}
	for _, a := range fl.Roster.Agents {
		out[a.Name] = a.Parent()
	}
	for _, a := range fl.Agents {
		if _, ok := out[a.Name]; !ok && a.Parent != "" {
			out[a.Name] = a.Parent
		}
	}
	return out
}

// top is whether name is a top agent: one with no reports_to, whose parent
// is so the operator (formation.Agent.Parent). The one test of it.
func top(parent map[string]string, name string) bool {
	p, ok := parent[name]
	return ok && p == formation.Operator
}

// under is whether t reports to lead, at any depth.
func under(parent map[string]string, t, lead string) bool {
	seen := map[string]bool{}
	for p := parent[t]; p != "" && p != formation.Operator && !seen[p]; p = parent[p] {
		if p == lead {
			return true
		}
		seen[p] = true
	}
	return false
}

// mayList is who may act on t: its leads up the tree, the top agents, then
// a person.
func mayList(parent map[string]string, t string) string {
	var who []string
	seen := map[string]bool{}
	for p := parent[t]; p != "" && p != formation.Operator && !seen[p]; p = parent[p] {
		if !top(parent, p) {
			who = append(who, p)
		}
		seen[p] = true
	}
	for _, a := range sortedNames(parent) {
		if top(parent, a) {
			who = append(who, a+" (a top agent, no reports_to)")
		}
	}
	who = append(who, "a person")
	if len(who) == 1 {
		return who[0]
	}
	return strings.Join(who[:len(who)-1], ", ") + " or " + who[len(who)-1]
}

func sortedNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
