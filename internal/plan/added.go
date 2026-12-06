package plan

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// AddedTrusts is a line for each directory an apply of p would trust beyond
// the folder each start is made in (R1), as rt names the write. adds says
// what a start of agent in home hands the runtime, and the root its folder's
// own trust covers; refusal is why the home's file would not be written, ""
// when it can. Each write is said once.
func AddedTrusts(ctx context.Context, rt spec.Runtime, p Plan, adds func(agent, home string) (root string, dirs []string), refusal func(home string) string) []string {
	t, ok := rt.(spec.AddedTruster)
	if !ok {
		return nil
	}
	var out []string
	said := map[string]bool{}
	for _, act := range p.Actions {
		if !act.Starts() || act.Home == "" {
			continue
		}
		root, dirs := adds(act.Agent, act.Home)
		for _, dir := range dirs {
			key, write := t.AddedTrustWrite(ctx, act.Home, dir)
			if write == "" || key == root || said[write] {
				continue
			}
			said[write] = true
			then := "--apply trusts it first, setting " + write
			if why := refusal(act.Home); why != "" {
				then = "--apply refuses this start, since " + why
			}
			out = append(out, fmt.Sprintf("%s: the runtime in %s has not trusted %s, a directory this start adds: %s", act.Agent, act.Home, key, then))
		}
	}
	return out
}

// Unaccepted is a warning for each start p makes of an agent whose mode the
// runtime wants a one-time disclaimer accepted for, in a home that has not
// accepted it: the session would sit at the runtime's acceptance dialog,
// which only a person answers. It is once per home, and says what an apply
// does about it.
func Unaccepted(ctx context.Context, rt spec.Runtime, p Plan, agents []Agent) []string {
	acc, ok := rt.(spec.Accepter)
	if !ok {
		return nil
	}
	var out []string
	for _, act := range p.Actions {
		if !act.Starts() || act.Home == "" {
			continue
		}
		for _, a := range agents {
			if a.Name != act.Agent || a.Effective.Mode == "" {
				continue
			}
			if w := acc.Unaccepted(ctx, act.Home, a.Effective.Mode); w != "" {
				out = append(out, fmt.Sprintf("%s: the runtime in %s has not accepted %s, so this start sits at its acceptance dialog until it does%s", act.Agent, act.Home, a.Effective.Mode, w))
			}
		}
	}
	return out
}
