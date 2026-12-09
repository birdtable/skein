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

// unattendedFetch is how long a watch round waits for the phase file's
// fetch, as the brief does: a stale phase serves past it.
const unattendedFetch = 8 * time.Second

// Unattended is whether f's phase now is one nobody watches, and the notice
// kinds its [states.<name>] tell still sends a person, for a watch round. A
// phase unread, or none, is attended: whether a person may be told fails
// open (R9), so the routes tell as they say.
func Unattended(f *formation.Formation, dirs paths.Dirs, now time.Time, source func(paths.Dirs, *formation.Formation) (phase.Source, error)) func(context.Context) (bool, []string) {
	return func(ctx context.Context) (bool, []string) {
		if f.Phase == nil {
			return false, nil
		}
		src, err := source(dirs, f)
		if err != nil {
			return false, nil
		}
		ctx, cancel := context.WithTimeout(ctx, unattendedFetch)
		defer cancel()
		r := phase.Read(ctx, f, src, phase.Options{Fetch: true, TakeStale: true, Now: func() time.Time { return now }, Dirs: dirs})
		return r.Unattended(), r.Rules.Tell
	}
}
