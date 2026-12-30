package prune

import (
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// registered is the real registry as the port reads it, as the commands hand it in.
type registered struct{}

// Projects is every registered project, its roster read.
func (registered) Projects(d paths.Dirs) ([]Registered, error) {
	ps, err := projectscope.Projects(d)
	if err != nil {
		return nil, err
	}
	out := make([]Registered, 0, len(ps))
	for _, p := range ps {
		out = append(out, Registered{Name: p.Name, File: p.File, Status: p.Status,
			Read: p.Status == projectscope.OK, Unreadable: p.Status == projectscope.Unreadable, Formation: p.Formation, Err: p.Err})
	}
	return out, nil
}

// Roster is the file registered under project.
func (registered) Roster(d paths.Dirs, project string) (string, bool, error) {
	e, ok, err := registry.Lookup(d, project)
	return e.File, ok, err
}
