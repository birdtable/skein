package lifecycle

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

// A PhaseAhead is the fresh phase read a releasing crew's first phase check
// makes (plan and up), begun before the crew reads its fleet, so its fetch
// runs beside that read and not after it: on a four-fleet machine the fetch
// was 0.9 s of up's plan. The check waits for it and takes its answer in
// place of reading again. It reads as the check would have: the source
// first, fetched, past the cache a round wrote.
type PhaseAhead struct {
	done chan struct{}
	r    phase.Reading
	err  error
}

// AheadPhase begins f's fresh phase read now, nil where f names no phase.
func AheadPhase(ctx context.Context, f *formation.Formation, dirs paths.Dirs, now func() time.Time, source func(paths.Dirs, *formation.Formation) (observe.PhaseSource, error)) *PhaseAhead {
	if f.Phase == nil {
		return nil
	}
	a := &PhaseAhead{done: make(chan struct{})}
	go func() {
		defer close(a.done)
		a.err = step.Guard(ctx, func() error {
			src, err := source(dirs, f)
			if err != nil {
				return err
			}
			a.r = observe.Phase(ctx, f, src, observe.PhaseOptions{Fetch: true, Fresh: true, Now: now, Dirs: dirs})
			return nil
		})()
	}()
	return a
}

// wait is a's reading once it is made, or ctx's error first.
func (a *PhaseAhead) wait(ctx context.Context) (phase.Reading, error) {
	select {
	case <-a.done:
		return a.r, a.err
	case <-ctx.Done():
		return phase.Reading{}, ctx.Err()
	}
}

// A PhaseFirst is how a crew's first phase read is made: Releases is the
// crew's (plan's and up's), whose first read goes to the source, past the
// cache a watch's round wrote; Read notes that it was made, so the reads
// after take what it cached; Ahead, where not nil, is that read already
// begun (AheadPhase).
type PhaseFirst struct {
	Releases, Read *bool
	Ahead          *PhaseAhead
}

// PhaseGuard is R4's phase check for f, none where f names no phase. A guard
// fetches and never takes a stale read; first says how its first read is
// made.
func PhaseGuard(f *formation.Formation, dirs paths.Dirs, now func() time.Time, first PhaseFirst, source func(paths.Dirs, *formation.Formation) (observe.PhaseSource, error)) guard.Phase {
	var ph guard.Phase
	if f.Phase == nil {
		return ph
	}
	ph.Read = func(ctx context.Context) (guard.PhaseReading, error) {
		fresh := *first.Releases && !*first.Read
		var r phase.Reading
		if fresh && first.Ahead != nil {
			got, err := first.Ahead.wait(ctx)
			if err != nil {
				return guard.PhaseReading{}, err
			}
			*first.Read, r = true, got
		} else {
			src, err := source(dirs, f)
			if err != nil {
				return guard.PhaseReading{}, err
			}
			*first.Read = true
			r = observe.Phase(ctx, f, src, observe.PhaseOptions{Fetch: true, Fresh: fresh, Now: now, Dirs: dirs})
		}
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
func Unattended(f *formation.Formation, dirs paths.Dirs, now time.Time, source func(paths.Dirs, *formation.Formation) (observe.PhaseSource, error)) func(context.Context) (bool, []string) {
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
		r := observe.Phase(ctx, f, src, observe.PhaseOptions{Fetch: true, TakeStale: true, Now: func() time.Time { return now }, Dirs: dirs})
		return r.Unattended(), r.Rules.Tell
	}
}
