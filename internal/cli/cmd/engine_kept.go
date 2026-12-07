package cmd

// What skein-engine keeps of a fleet for its commands: the messages its
// agents send, counted, and the CI runs they wait on.

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineKept is the client of what the Engine whose state folder it is
// given keeps; cmd/skein wires engineclient's.
var EngineKept func(state string) spec.EngineKept //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// engineKept is the Engine's record in the state folder state, one that
// answers nothing where none is wired.
func engineKept(state string) spec.EngineKept {
	if EngineKept == nil {
		return spec.UnwiredKept{}
	}
	return EngineKept(state)
}

// notRecorded says err and ends a wait that was not recorded: not ready,
// naming the line to type, where the Engine did not answer or does not own
// the fleet, and failed for anything else.
func notRecorded(err error) int {
	if errors.Is(err, spec.ErrEngineDown) || errors.Is(err, spec.ErrEngineNotOwned) {
		return ending.As(ending.NotReady, ui.Die("%v: the Engine keeps the waits, and %s hands it the fleet", err, upWatchLine()))
	}
	return ending.As(ending.Failed, ui.Die("%v", err))
}
