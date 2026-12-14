package plan

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// NoTrustLine is what the plan says --apply does about a folder the runtime
// has not trusted when skein.toml's trust_folders is false.
const NoTrustLine = "trust_folders is false in skein.toml, so --apply writes no trust and a person answers the dialog"

// UntrustedLine is the plan's line for act, a start whose folder's root its
// home has not trusted: what --apply does about it. refusal is why the home's
// file would not be written, "" when it can; write names the write, as
// ", setting ..." or ""; trusts false is trust_folders off.
func UntrustedLine(act Action, root, refusal, write string, trusts bool) string {
	then := "--apply trusts it first" + write + " (once per clone)"
	switch {
	case !trusts:
		then = NoTrustLine
	case refusal != "":
		then = "--apply refuses this start, since " + refusal
	}
	return fmt.Sprintf("%s: the runtime in %s has not trusted %s, so this start sits at its trust dialog until it is trusted: %s", act.Agent, act.Home, root, then)
}

// AddedTrusts is a line for each directory an apply of p would trust beyond
// the folder each start is made in (R1), as rt names the write. adds says
// what a start of agent in home hands the runtime, and the root its folder's
// own trust covers; refusal is why the home's file would not be written, ""
// when it can. trusts false is trust_folders off: the line says --apply
// leaves the dialog to a person. Each write is said once.
func AddedTrusts(ctx context.Context, rt spec.Runtime, p Plan, adds func(agent, home string) (root string, dirs []string), refusal func(home string) string, trusts bool) []string {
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
			switch why := refusal(act.Home); {
			case !trusts:
				then = NoTrustLine
			case why != "":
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

// MovesOffLine is what the plan says about an account switch while the
// machine's approve_moves is off: the runtime's dialog may appear.
const MovesOffLine = "approve_moves is off in machine.toml, so --apply approves no account moves and a switch of account may hold a session at the account dialog until a person answers"

// UnapprovedMoves is a line for each home a start of p runs in whose
// runtime has account moves to approve, once per home: what an apply writes
// first, so a switch of account holds none of its sessions at the runtime's
// account dialog. With approve_moves off in machine.toml it writes none, and
// says once that the dialog may appear.
func UnapprovedMoves(ctx context.Context, rt spec.Runtime, p Plan, approves bool) []string {
	m, ok := rt.(spec.MoveApprover)
	if !ok {
		return nil
	}
	var out []string
	said := map[string]bool{}
	for _, act := range p.Actions {
		if !act.Starts() || act.Home == "" || said[act.Home] {
			continue
		}
		if !approves {
			return []string{MovesOffLine}
		}
		said[act.Home] = true
		if n := m.UnapprovedMoves(ctx, act.Home); n > 0 {
			out = append(out, fmt.Sprintf("%s: --apply approves %d moves between the accounts home %s has known, in the runtime's own file, so a switch of account holds no session at the account dialog", act.Agent, n, act.Home))
		}
	}
	return out
}
