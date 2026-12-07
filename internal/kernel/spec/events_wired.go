package spec

import (
	"context"
	"fmt"
	"sync"
	"time"
)

var (
	eventsMu sync.Mutex                                                                       //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
	events   func(state string) EventSource                                                   //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
	appends  func(ctx context.Context, state string, events EngineEvents, e SpoolEvent) error //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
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

// RegisterSpoolAppend wires appendTo as the build's write of a line to the
// spool under a state folder, given to the engine's events as well where
// they are not nil, and returns a function that puts back what was wired
// before, for a test's cleanup. The Orchestrator's watch step records each
// notice through it and imports no facts/spool (D1).
func RegisterSpoolAppend(appendTo func(ctx context.Context, state string, events EngineEvents, e SpoolEvent) error) (restore func()) {
	eventsMu.Lock()
	defer eventsMu.Unlock()
	prev := appends
	appends = appendTo
	return func() {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		appends = prev
	}
}

// SpoolAppend appends e to the spool under the state folder state and gives
// it to events, as the build wired it, or is ErrNotRegistered naming it.
func SpoolAppend(ctx context.Context, state string, events EngineEvents, e SpoolEvent) error {
	eventsMu.Lock()
	appendTo := appends
	eventsMu.Unlock()
	if appendTo == nil {
		return fmt.Errorf("the spool's write: %w", ErrNotRegistered)
	}
	return appendTo(ctx, state, events, e)
}

// A KindSource is an EventSource that reads the rows beside its lines by
// kind, for a reader of one kind over a long span.
type KindSource interface { //nolint:iface // port: implemented and asserted outside this package
	EventSource
	// OfKind is Between with the rows of other kinds left out; the lines
	// are of every kind either way.
	OfKind(project, kind string, from, to time.Time) (SpoolRead, error)
}

// ReadKind is src's events of project from from to to for a reader of kind
// alone, asked by kind where src can be.
func ReadKind(src EventSource, project, kind string, from, to time.Time) (SpoolRead, error) {
	if k, ok := src.(KindSource); ok {
		return k.OfKind(project, kind, from, to)
	}
	return src.Between(project, from, to)
}
