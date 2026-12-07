package registry

import (
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Port is the registry under Dirs as the spec.ProjectRosters port: the
// Orchestrator's code reads it there and imports no registry.
type Port struct{ Dirs paths.Dirs }

var _ spec.ProjectRosters = Port{}

// Rosters is each registered project's roster file, by its name, as Read
// reads them.
func (p Port) Rosters() (map[string]string, error) {
	entries, err := Read(p.Dirs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[e.Name] = e.File
	}
	return out, nil
}

// Wire wires the registry under each state folder as the build's
// spec.ProjectRosters.
func Wire() func() {
	return spec.RegisterProjectRosters(func(state string) spec.ProjectRosters { return Port{Dirs: paths.Dirs{State: state}} })
}
