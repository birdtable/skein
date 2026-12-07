package spec

import (
	"fmt"
	"sync"
)

// SpoolSessionEnd is the kind of a session's last line in the spool: the
// session ended, as its runtime said.
const SpoolSessionEnd = "session.end"

var (
	eventsMu sync.Mutex                     //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
	events   func(state string) EventSource //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
)

// RegisterEvents wires at as the build's spool, the one under a state
// folder, and returns a function that puts back what was wired before, for
// a test's cleanup. The Orchestrator reads the spool through it and imports
// no facts/spool (D1).
func RegisterEvents(at func(state string) EventSource) (restore func()) {
	eventsMu.Lock()
	defer eventsMu.Unlock()
	prev := events
	events = at
	return func() {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		events = prev
	}
}

// WiredEvents is the spool under the state folder state that the build
// wired, or ErrNotRegistered naming it.
func WiredEvents(state string) (EventSource, error) {
	eventsMu.Lock()
	defer eventsMu.Unlock()
	if events == nil {
		return nil, fmt.Errorf("the spool: %w", ErrNotRegistered)
	}
	return events(state), nil
}
