package phase

import (
	"context"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Sight is f's phase as the brief reads it, without the fetch: what asks it
// changes nothing, not even a clone's remote-tracking refs, so past the
// cache's max_age it takes the clone's last fetch and marks it stale. Its
// clone and its cache are where d places them.
func Sight(ctx context.Context, d paths.Dirs, f *formation.Formation) spec.PhaseSight {
	src, err := SourceOf(d, f)
	if err != nil {
		return spec.PhaseSight{Configured: true, Err: err}
	}
	r := Read(ctx, f, src, Options{TakeStale: true, Dirs: d})
	return spec.PhaseSight{Configured: r.Configured, Name: r.File.Phase, Since: r.File.Since, Stale: r.Stale, Err: r.Err}
}

// Wire wires Sight as the build's spec.PhaseSeer.
func Wire() func() {
	return spec.RegisterPhaseSeer(spec.PhaseSeer[*formation.Formation](Sight))
}
