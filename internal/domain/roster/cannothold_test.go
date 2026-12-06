package roster

import (
	"maps"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// declared is a runtime's declaration with every capability on but those
// given, as claude's adapter declares it when none is given but account.
func declared(not map[spec.Capability]spec.CapEntry) spec.Caps {
	c := spec.Caps{}
	for _, name := range spec.Capabilities {
		c[name] = spec.CapEntry{State: spec.CapOn}
	}
	maps.Copy(c, not)
	return c
}

// An agent on a runtime that declares guard-closed and wake-idle off is
// told it cannot hold those two, with the runtime's reasons, and an agent
// on claude, which holds every guard and has only the account off, is told
// nothing. A partial guard is named with its reason, one the runtime leaves
// undeclared is named too, and a guard the agent does not turn on is not.
//
// What it costs when this fails: plan says a push gate holds for an agent
// whose runtime lets a failed hook through, or warns about guards on
// claude that it holds.
func TestCannotHold(t *testing.T) {
	t.Parallel()
	other := declared(map[spec.Capability]spec.CapEntry{
		spec.CapGuardClosed: {State: spec.CapOff, Reason: "a failed hook lets the call through"},
		spec.CapWakeIdle:    {State: spec.CapOff, Reason: "no hook fires while the session is idle"},
	})
	want := []Unheld{
		{spec.CapGuardClosed, "a failed hook lets the call through"},
		{spec.CapWakeIdle, "no hook fires while the session is idle"},
	}
	if got := CannotHold(other, nil); !slices.Equal(got, want) {
		t.Errorf("a runtime with guard-closed and wake-idle off: %v, want %v", got, want)
	}

	claude := declared(map[spec.Capability]spec.CapEntry{
		spec.CapAccount: {State: spec.CapOff, Reason: "the runtime reads no account"},
	})
	if got := CannotHold(claude, nil); len(got) != 0 {
		t.Errorf("claude: %v, want none", got)
	}

	if got := CannotHold(other, []spec.Capability{spec.CapWakeIdle, spec.CapAccount}); !slices.Equal(got, want[1:]) {
		t.Errorf("an agent that turns on only the idle wake: %v, want %v", got, want[1:])
	}

	part := declared(map[spec.Capability]spec.CapEntry{spec.CapStopBlock: {State: spec.CapPartial, Reason: "holds a stop once"}})
	delete(part, spec.CapAskBlock)
	wantPart := []Unheld{{spec.CapAskBlock, "the runtime does not declare it"}, {spec.CapStopBlock, "partial: holds a stop once"}}
	if got := CannotHold(part, nil); !slices.Equal(got, wantPart) {
		t.Errorf("a partial and an undeclared guard: %v, want %v", got, wantPart)
	}
}
