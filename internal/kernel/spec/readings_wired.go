package spec

import (
	"context"
	"fmt"
	"sync"
)

// A Readings reads the Engine's kept reading of a fleet (EngineReading):
// a send plans from its world, and the Orchestrator's code imports no
// Engine client. An Engine that does not answer is an error, which a
// caller reads as "read otherwise", never as a fleet with nothing in it.
type Readings interface {
	Reading(ctx context.Context, project string) (EngineReading, error)
}

var (
	readingsMu sync.Mutex                  //nolint:gochecknoglobals // the build's one wiring seam, as the measures'; cmd/skein's init fills it
	readingsAt func(state string) Readings //nolint:gochecknoglobals // the build's one wiring seam, as the measures'; cmd/skein's init fills it
)

// RegisterReadings wires at as the build's readings, the Engine's under a
// state folder, and returns a function that puts back what was wired
// before, for a test's cleanup.
func RegisterReadings(at func(state string) Readings) (restore func()) {
	readingsMu.Lock()
	defer readingsMu.Unlock()
	prev := readingsAt
	readingsAt = at
	return func() {
		readingsMu.Lock()
		defer readingsMu.Unlock()
		readingsAt = prev
	}
}

// WiredReadings is the readings of the Engine under the state folder state
// that the build wired, or ErrNotRegistered naming them.
func WiredReadings(state string) (Readings, error) {
	readingsMu.Lock()
	defer readingsMu.Unlock()
	if readingsAt == nil {
		return nil, fmt.Errorf("the Engine's readings: %w", ErrNotRegistered)
	}
	return readingsAt(state), nil
}
