// Package viewfake is the Host's side of the view's reader in memory.
package viewfake

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ViewHost is the Host's side of the view's reader, as a test fills it: the
// projects it opens and the phase it sees. Err fails the projects.
type ViewHost[F any] struct {
	Opened []spec.OpenedProject[F]
	Sight  spec.PhaseSight
	Err    error
}

// Projects is a spec.ProjectOpener.
func (v *ViewHost[F]) Projects(paths.Dirs) ([]spec.OpenedProject[F], error) {
	return v.Opened, v.Err
}

// Phase is a spec.PhaseSeer.
func (v *ViewHost[F]) Phase(context.Context, paths.Dirs, F) spec.PhaseSight { return v.Sight }

// ViewAccounts is a switcher in folder dir whose reading is Rows, found by no
// machine: its homes are Found.
func ViewAccounts(dir string, found []spec.ConfigHome, rows ...spec.SwitcherRow) spec.ViewAccounts {
	return spec.ViewAccounts{
		Dir:  func() (string, error) { return dir, nil },
		Read: func(string) (spec.SwitcherSight, error) { return spec.SwitcherSight{Rows: rows}, nil },
		Homes: func(paths.Dirs, string, []spec.ExtraHome, spec.Home) []spec.ConfigHome {
			return found
		},
	}
}

// Bindings reads the bindings it holds, by project and agent, and fails
// with spec.ErrNotRegistered for one it does not.
func Bindings(held ...spec.Binding) spec.BindingRead {
	return func(_ context.Context, _ paths.Dirs, project, agent string) (spec.Binding, error) {
		for _, b := range held {
			if b.Project == project && b.Agent == agent {
				return b, nil
			}
		}
		return spec.Binding{}, spec.ErrNotRegistered
	}
}
