package doctor

import (
	"reflect"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// rule is the roster's rule as the wiring hands it in, written out here for the five guards:
// off or partial or undeclared is unheld, and uses nil is every guard.
func rule(caps spec.Caps, uses []spec.Capability) []Unheld {
	var out []Unheld
	for _, g := range []spec.Capability{spec.CapGuardDynamic, spec.CapGuardClosed, spec.CapAskBlock, spec.CapWakeIdle, spec.CapStopBlock} {
		if uses != nil && !slices.Contains(uses, g) {
			continue
		}
		switch e, ok := caps[g]; {
		case !ok:
			out = append(out, Unheld{g, "the runtime does not declare it"})
		case e.State == spec.CapPartial:
			out = append(out, Unheld{g, "partial: " + e.Reason})
		case e.State == spec.CapOff:
			out = append(out, Unheld{g, e.Reason})
		}
	}
	return out
}

// Each agent's unheld guards are a finding each, in the roster's order and then the rule's,
// with the runtime's reason, the fix line and the plain line that nothing is refused; an agent
// whose runtime holds all it uses has none, and a guard the agent does not use is not named.
//
// What it costs when this fails: doctor says the roster is fine while an agent runs without
// the guard a person relies on, or names the gap with nothing to do about it.
func TestEachGuardAnAgentCannotHoldIsAFindingWithItsFix(t *testing.T) {
	t.Parallel()
	all := spec.Caps{}
	for _, g := range []spec.Capability{spec.CapGuardDynamic, spec.CapGuardClosed, spec.CapAskBlock, spec.CapWakeIdle, spec.CapStopBlock} {
		all[g] = spec.CapEntry{State: spec.CapOn}
	}
	gaps := spec.Caps{
		spec.CapGuardDynamic: {State: spec.CapOn},
		spec.CapGuardClosed:  {State: spec.CapOff, Reason: "its hooks fail open"},
		spec.CapAskBlock:     {State: spec.CapPartial, Reason: "only in a terminal"},
		spec.CapWakeIdle:     {State: spec.CapOn},
	}
	got := Guards([]Agent{
		{Name: "hub", Caps: all},
		{Name: "builder-2", Caps: gaps},
		{Name: "builder-3", Caps: gaps, Uses: []spec.Capability{spec.CapGuardDynamic, spec.CapAskBlock}},
	}, rule)
	f := func(agent string, g spec.Capability, reason string) GuardFinding {
		return GuardFinding{Agent: agent, Guard: g, Reason: reason,
			Fix:    "move the agent to a runtime that declares the guard, or accept the gap in the roster",
			Refuse: "nothing is refused here: the agent still starts without the guard"}
	}
	want := []GuardFinding{
		f("builder-2", spec.CapGuardClosed, "its hooks fail open"),
		f("builder-2", spec.CapAskBlock, "partial: only in a terminal"),
		f("builder-2", spec.CapStopBlock, "the runtime does not declare it"),
		f("builder-3", spec.CapAskBlock, "partial: only in a terminal"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the findings:\n got %+v\nwant %+v", got, want)
	}
	if got := Guards([]Agent{{Name: "hub", Caps: all}}, rule); len(got) != 0 {
		t.Errorf("a runtime that holds every guard: %+v", got)
	}
}
