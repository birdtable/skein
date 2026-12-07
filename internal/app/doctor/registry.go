package doctor

import (
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
)

// Registry is the project registry as prune reads it.
type Registry struct{}

// Projects is every registered project, its roster read.
func (Registry) Projects(d paths.Dirs) ([]prune.Registered, error) {
	ps, err := registry.Projects(d)
	if err != nil {
		return nil, err
	}
	out := make([]prune.Registered, 0, len(ps))
	for _, p := range ps {
		out = append(out, prune.Registered{Name: p.Name, File: p.File, Status: p.Status,
			Read: p.Status == registry.OK, Unreadable: p.Status == registry.Unreadable, Formation: p.Formation, Err: p.Err})
	}
	return out, nil
}

// Roster is the file registered under project.
func (Registry) Roster(d paths.Dirs, project string) (string, bool, error) {
	e, ok, err := registry.Lookup(d, project)
	return e.File, ok, err
}
