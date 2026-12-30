package observe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/phasecache"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// A PhaseSource is where the phase file is read from. fetch is whether it
// may go to the network first, within the fetch's own time limit.
type PhaseSource interface {
	Read(ctx context.Context, fetch bool) ([]byte, error)
}

// GitPhase is the phase file on the remote default branch of a main clone,
// read through Git.
type GitPhase struct {
	Git         spec.Git
	Clone, File string
}

// anyAge is the age no fetch is young enough for, so FetchIfOld always
// fetches, whatever the clock did since the last one.
const anyAge = time.Duration(math.MinInt64)

// Read fetches when asked, then reads the file on the default branch. A
// failed fetch is the reading's error: an old ref is not today's phase.
func (g GitPhase) Read(ctx context.Context, fetch bool) ([]byte, error) {
	if fetch {
		if _, err := g.Git.FetchIfOld(ctx, g.Clone, anyAge, time.Now()); err != nil {
			return nil, err
		}
	}
	return g.Git.Show(ctx, g.Clone, g.File)
}

// PhaseSourceOf is git's source for f's [phase], its clone placed by d, nil
// when there is none.
func PhaseSourceOf(git spec.Git, d paths.Dirs, f *roster.Formation) (PhaseSource, error) { //nolint:iface // port: the source a phase is read through, which a test puts its own in place of
	if f.Phase == nil {
		return nil, nil
	}
	clone, err := f.CloneDir(d, f.Phase.Repo)
	if err != nil {
		return nil, err
	}
	return GitPhase{Git: git, Clone: clone, File: f.Phase.File}, nil
}

// FakePhase is a PhaseSource a test fills: Body, or Err, and how often it
// was asked.
type FakePhase struct {
	Body    []byte
	Err     error
	Calls   int
	Fetched int
}

// Read is Body or Err.
func (f *FakePhase) Read(_ context.Context, fetch bool) ([]byte, error) {
	f.Calls++
	if fetch {
		f.Fetched++
	}
	return f.Body, f.Err
}

// PhaseOptions are how one caller reads: whether it may fetch, and whether
// it takes a stale read when the fetch fails (the brief does; a guard never).
type PhaseOptions struct {
	Fetch     bool
	TakeStale bool
	// Fresh reads the source first, whatever the cache's age, and falls back
	// to a cache younger than max_age only when the source can't be read: a
	// command a person runs (plan, up) reads the phase as it is now, not as a
	// round before them cached it.
	Fresh bool
	Now   func() time.Time
	// Dirs is skein's folders: the cache in its state folder.
	Dirs paths.Dirs
}

// Phase is f's phase now: the cache while it is younger than max_age, else
// the source, whose fresh read is cached. With o.Fresh the source comes first.
func Phase(ctx context.Context, f *roster.Formation, src PhaseSource, o PhaseOptions) phase.Reading {
	if f.Phase == nil {
		return phase.Reading{}
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	path, err := phasecache.Path(o.Dirs, f.Project)
	if err != nil {
		return unreadPhase(err)
	}
	c, ok := phasecache.Read(path)
	young := ok && phase.Young(c.At, now(), f.Phase.Age())
	if young && (!o.Fresh || !o.Fetch || src == nil) {
		return keptPhase(f, c)
	}
	if src == nil {
		return unreadPhase(errors.New("no source for the phase file"))
	}
	b, err := src.Read(ctx, o.Fetch)
	if err == nil && o.Fetch {
		r := judged(f, b, now())
		if r.Err == nil {
			_ = step.Act(ctx, func(context.Context) error { return phasecache.Write(path, phasecache.Kept{At: r.At, Body: b}) }) //nolint:errcheck // a cache: the next read fetches again
		}
		return r
	}
	if young {
		return keptPhase(f, c)
	}
	if o.TakeStale {
		if err != nil {
			b, err = src.Read(ctx, false)
		}
		if err == nil {
			r := judged(f, b, time.Time{})
			r.Stale = true
			return r
		}
	}
	if err == nil {
		err = fmt.Errorf("the cached phase is older than max_age %s, and this reader may not fetch", f.Phase.Age())
	}
	return unreadPhase(fmt.Errorf("%s: %w", phaseFile(f), err))
}

// unreadPhase is a configured phase that err kept from being read.
func unreadPhase(err error) phase.Reading { return phase.Reading{Configured: true, Err: err} }

// keptPhase is the reading of what the cache keeps, said to be cached.
func keptPhase(f *roster.Formation, c phasecache.Kept) phase.Reading {
	r := judged(f, c.Body, c.At)
	r.Cached = true
	return r
}

// judged is b as f's roster reads it.
func judged(f *roster.Formation, b []byte, at time.Time) phase.Reading {
	return phase.Judge(phaseFile(f), b, at, func(name string) (phase.Rules, bool) {
		p, ok := f.Phases[name]
		return PhaseRules(p), ok
	})
}

// phaseFile names f's phase file in an error: "phase.json in acme/hq".
func phaseFile(f *roster.Formation) string { return f.Phase.File + " in " + f.Phase.Repo }

// PhaseRules is the roster's table of a phase as domain/phase takes it.
func PhaseRules(p roster.PhaseRules) phase.Rules {
	return phase.Rules{Roles: p.Roles, Repos: p.Repos, Unattended: p.Unattended, Ask: p.Ask, Tell: p.Tell, AskMode: p.AskMode}
}

// PhaseSight is f's phase as the view reads it, through git and without the
// fetch: what asks it changes nothing, not even a clone's remote-tracking
// refs, so past the cache's max_age it takes the clone's last fetch and marks
// it stale. Its clone and its cache are where d places them.
func PhaseSight(ctx context.Context, git spec.Git, d paths.Dirs, f *roster.Formation) spec.PhaseSight {
	src, err := PhaseSourceOf(git, d, f)
	if err != nil {
		return spec.PhaseSight{Configured: true, Err: err}
	}
	r := Phase(ctx, f, src, PhaseOptions{TakeStale: true, Dirs: d})
	return spec.PhaseSight{Configured: r.Configured, Name: r.File.Phase, Since: r.File.Since, Stale: r.Stale, Err: r.Err}
}

// WirePhase wires PhaseSight through git as the build's spec.PhaseSeer.
func WirePhase(git spec.Git) func() {
	return spec.RegisterPhaseSeer(func(ctx context.Context, d paths.Dirs, f *roster.Formation) spec.PhaseSight {
		return PhaseSight(ctx, git, d, f)
	})
}
