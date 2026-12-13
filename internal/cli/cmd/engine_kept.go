package cmd

// What skein-engine keeps of a fleet for its commands: the messages its
// agents send, counted, and the CI runs they wait on.

import (
	"github.com/birdtable/skein/internal/kernel/spec"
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
