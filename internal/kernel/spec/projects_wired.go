package spec

import (
	"fmt"
	"sync"
)

// A ProjectRosters is the machine's registry of projects as the
// Orchestrator's code reads it: each registered project's roster file, by
// the project's name. An error, never an empty map, where the registry
// could not be read.
type ProjectRosters interface {
	Rosters() (map[string]string, error)
}

var (
	projectsMu sync.Mutex                        //nolint:gochecknoglobals // the build's one wiring seam, as WiredEvents's; cmd/skein's init fills it
	projectsAt func(state string) ProjectRosters //nolint:gochecknoglobals // the build's one wiring seam, as WiredEvents's; cmd/skein's init fills it
)

// RegisterProjectRosters wires at as the build's registry of projects, the
// one under a state folder, and returns a function that puts back what was
// wired before, for a test's cleanup. The Orchestrator's code reads it
// there and imports no registry.
func RegisterProjectRosters(at func(state string) ProjectRosters) (restore func()) {
	projectsMu.Lock()
	defer projectsMu.Unlock()
	prev := projectsAt
	projectsAt = at
	return func() {
		projectsMu.Lock()
		defer projectsMu.Unlock()
		projectsAt = prev
	}
}

// WiredProjectRosters is the registry under the state folder state that
// the build wired, or ErrNotRegistered naming it.
func WiredProjectRosters(state string) (ProjectRosters, error) {
	projectsMu.Lock()
	defer projectsMu.Unlock()
	if projectsAt == nil {
		return nil, fmt.Errorf("the machine's registry of projects: %w", ErrNotRegistered)
	}
	return projectsAt(state), nil
}
