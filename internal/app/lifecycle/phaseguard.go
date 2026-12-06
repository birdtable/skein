package lifecycle

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/phase"
)

// PhaseGuard is R4's phase check for f, none where f names no phase. A guard
// fetches and never takes a stale read. Where releases holds (plan and up),
// the first read goes to the source, past the cache a watch's round wrote,
// and read notes it, so the reads after take what that one cached (#3473).
func PhaseGuard(f *formation.Formation, dirs paths.Dirs, now func() time.Time, releases, read *bool, source func(paths.Dirs, *formation.Formation) (phase.Source, error)) guard.Phase {
	var ph guard.Phase
	if f.Phase == nil {
		return ph
	}
	ph.Read = func(ctx context.Context) (guard.PhaseReading, error) {
		src, err := source(dirs, f)
		if err != nil {
			return guard.PhaseReading{}, err
		}
		fresh := *releases && !*read
		*read = true
		r := phase.Read(ctx, f, src, phase.Options{Fetch: true, Fresh: fresh, Now: now, Dirs: dirs})
		if !r.Known() {
			return guard.PhaseReading{}, r.Err
		}
		out := guard.PhaseReading{Name: r.File.Phase, Decision: r.File.Decision, Known: true, Roles: r.Rules.Roles}
		if r.Cached {
			out.Cached, out.Age = true, now().Sub(r.At)
		}
		return out, nil
	}
	return ph
}
