package launcher

// What the launchers share once each runs its program in its own adapter:
// tmux in adapters/launcher/tmux and Superset in
// adapters/launcher/superset, each with its own run. The claude launcher
// keeps Refuse until its handle, list and close are checked live.

import (
	"context"
	"io"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EnvSettings is spec.EnvSettings, the variables a watch must run with to
// reach what the launchers started.
var EnvSettings = spec.EnvSettings

// RunnerFor is the Runner a launcher called name runs with, as it was
// registered (spec.Wired): tmux.Exec for tmux, superset.Exec for Superset,
// Refuse for every other, and for a
// name nothing registered.
func RunnerFor(name string) Runner { return spec.Wired.Runner(name) }

// HoldJob runs a heavy job's command through the host cmd/skein's wire
// registered (spec.Wired): adapters/launcher/tmux's. Its own lines go to w.
func HoldJob(ctx context.Context, w io.Writer, argv []string, record ...func(tree string) error) (int, error) {
	host, err := spec.Wired.Job()
	if err != nil {
		return 1, err
	}
	return host(ctx, w, argv, record...)
}
