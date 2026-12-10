package spec

import (
	"fmt"
	"sync"
)

// A Measures keeps what a pass measures of a fleet and measures again, by
// name, in skein's cache folder: a watch's round keeps the world it read
// through it, and the Orchestrator's code imports no facts/derived. One
// never kept, dropped or lost reads as fs.ErrNotExist.
type Measures interface {
	KeepMeasure(fleet, name string, v any) error
	ReadMeasure(fleet, name string, v any) error
	DropMeasure(fleet, name string) error
}

var (
	measuresMu sync.Mutex                  //nolint:gochecknoglobals // the build's one wiring seam, as the ledger's; cmd/skein's init fills it
	measuresAt func(cache string) Measures //nolint:gochecknoglobals // the build's one wiring seam, as the ledger's; cmd/skein's init fills it
)

// RegisterMeasures wires at as the build's measures, those under a cache
// folder, and returns a function that puts back what was wired before, for
// a test's cleanup.
func RegisterMeasures(at func(cache string) Measures) (restore func()) {
	measuresMu.Lock()
	defer measuresMu.Unlock()
	prev := measuresAt
	measuresAt = at
	return func() {
		measuresMu.Lock()
		defer measuresMu.Unlock()
		measuresAt = prev
	}
}

// WiredMeasures is the measures under the cache folder cache that the build
// wired, or ErrNotRegistered naming them.
func WiredMeasures(cache string) (Measures, error) {
	measuresMu.Lock()
	defer measuresMu.Unlock()
	if measuresAt == nil {
		return nil, fmt.Errorf("the measures: %w", ErrNotRegistered)
	}
	return measuresAt(cache), nil
}
