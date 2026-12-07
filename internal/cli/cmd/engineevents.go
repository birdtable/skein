package cmd

import (
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineEvents is the client of skein-engine's write of an event in a state
// folder, set by the binary; nil sends none.
var EngineEvents func(state string) spec.EngineEvents //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// engineEvents is state's engine as it takes events: none where none is
// wired, or where the state folder is no full path.
func engineEvents(state string) spec.EngineEvents {
	if EngineEvents == nil || !filepath.IsAbs(state) {
		return nil
	}
	return EngineEvents(state)
}
