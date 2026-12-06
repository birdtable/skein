package roster

import "github.com/birdtable/skein/internal/kernel/spec"

// Guards are the capabilities skein's guards stand on, in spec's order: the
// hook that can deny, the hook that blocks when it fails, the refused
// question, the idle wake and the held stop.
func Guards() []spec.Capability {
	return []spec.Capability{spec.CapGuardDynamic, spec.CapGuardClosed, spec.CapAskBlock, spec.CapWakeIdle, spec.CapStopBlock}
}

// An Unheld is a guard an agent's runtime cannot hold, and why.
type Unheld struct {
	Guard  spec.Capability
	Reason string
}

// CannotHold is each guard in uses that caps, the agent's runtime's
// declaration, does not hold on: off or partial, with the runtime's reason,
// or not declared at all. uses is the guards the agent's configuration
// turns on, nil for every guard; a capability that is no guard is ignored.
// The list is in Guards' order, and empty when the runtime holds them all.
func CannotHold(caps spec.Caps, uses []spec.Capability) []Unheld {
	want := map[spec.Capability]bool{}
	for _, g := range uses {
		want[g] = true
	}
	var out []Unheld
	for _, g := range Guards() {
		if uses != nil && !want[g] {
			continue
		}
		e, ok := caps[g]
		switch {
		case !ok:
			out = append(out, Unheld{g, "the runtime does not declare it"})
		case e.State == spec.CapOn:
		case e.State == spec.CapPartial:
			out = append(out, Unheld{g, "partial: " + e.Reason})
		default:
			out = append(out, Unheld{g, e.Reason})
		}
	}
	return out
}
