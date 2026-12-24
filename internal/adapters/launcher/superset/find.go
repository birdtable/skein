package superset

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Finder = (*Launcher)(nil)

// Find is whether superset is on this computer. It is looked for and not run,
// since each of its commands asks its host service, so no version is said.
func (*Launcher) Find(ctx context.Context) spec.Found {
	f := spec.Found{Name: "Superset"}
	e, err := environ.From(ctx)
	if err != nil {
		return f
	}
	switch _, err := supersetPath(e); {
	case err == nil:
		f.Here = spec.Yes
	case errors.Is(err, ErrNoSuperset):
		f.Here = spec.No
	}
	return f
}
