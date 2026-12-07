// Package viewfake is the Host's side of the view's reader in memory.
package viewfake

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ViewHost is the Host's side of the view's reader, as a test fills it: the
// projects it opens, the phase it sees and the feeds of the run logs it
// counts. Err fails the projects and the run logs.
type ViewHost[F, L any] struct {
	Opened []spec.OpenedProject[F]
	Sight  spec.PhaseSight
	Err    error
	// Fed counts the run logs' feeds that ran.
	Fed int
}

// Projects is a spec.ProjectOpener.
func (v *ViewHost[F, L]) Projects(paths.Dirs) ([]spec.OpenedProject[F], error) {
	return v.Opened, v.Err
}

// Phase is a spec.PhaseSeer.
func (v *ViewHost[F, L]) Phase(context.Context, paths.Dirs, F) spec.PhaseSight { return v.Sight }

// RunLogs is a spec.RunLogOpener.
func (v *ViewHost[F, L]) RunLogs(paths.Dirs, F, L) (spec.RunLogFeed, error) {
	return func(context.Context, spec.TranscriptStore) error {
		v.Fed++
		return nil
	}, v.Err
}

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
	return func(_ paths.Dirs, project, agent string) (spec.Binding, error) {
		for _, b := range held {
			if b.Project == project && b.Agent == agent {
				return b, nil
			}
		}
		return spec.Binding{}, spec.ErrNotRegistered
	}
}
