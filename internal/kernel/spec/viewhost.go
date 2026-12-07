package spec

// What the view's reader asks of the Host's code: the projects on the
// machine, a project's phase and its run logs. cmd/skein wires each from
// the package that reads it, so the reader imports none of them. F is a
// project's roster and L one place of its run logs: the kernel names
// neither.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// ProjectsFileName is the registry of projects, in skein's state folder.
const ProjectsFileName = "projects.toml"

// What an OpenedProject's roster file turned out to be.
const (
	ProjectOK           = "ok"
	ProjectMissing      = "missing"
	ProjectRenamed      = "renamed"
	ProjectUnreadable   = "unreadable"
	ProjectUnregistered = "unregistered"
)

// An OpenedProject is a project of the machine with its roster read, or why
// it was not.
type OpenedProject[F any] struct {
	Name      string
	File      string
	Status    string
	Formation F
	// Err is why Status is not ok.
	Err error
}

// A ProjectOpener is every project under d, opened, sorted by name.
type ProjectOpener[F any] func(d paths.Dirs) ([]OpenedProject[F], error)

// A PhaseSight is a project's phase as one reader saw it.
type PhaseSight struct {
	// Configured is false for a project with no [phase].
	Configured bool
	// Name and Since are the phase file's words.
	Name, Since string
	// Stale is a sight off the clone's last fetch.
	Stale bool
	// Err is why the phase is unread.
	Err error
}

// A PhaseSeer is f's phase now, read without a fetch.
type PhaseSeer[F any] func(ctx context.Context, d paths.Dirs, f F) PhaseSight

// RunLogFetchEvery is how often a clone's run logs are fetched.
const RunLogFetchEvery = time.Minute

// A RunLogFeed hands one place's run logs that changed to store.
type RunLogFeed func(ctx context.Context, store TranscriptStore) error

// A RunLogOpener is the feed of the run logs f reads at at, nil for logs
// that can't be fed.
type RunLogOpener[F, L any] func(d paths.Dirs, f F, at L) (RunLogFeed, error)

// A seat holds what the build wired in one place.
type seat struct {
	mu sync.Mutex
	v  any
}

var projectSeat, phaseSeat, runLogSeat seat //nolint:gochecknoglobals // the build's wiring seams, as WiredEvents's; cmd/skein's init fills them

func (s *seat) put(v any) (restore func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.v
	s.v = v
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.v = prev
	}
}

// seated is what s holds as a T, or ErrNotRegistered naming what.
func seated[T any](s *seat, what string) (T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.v.(T)
	if !ok {
		return v, fmt.Errorf("%s: %w", what, ErrNotRegistered)
	}
	return v, nil
}

// RegisterProjectOpener wires o as the build's opener of the machine's
// projects, and returns a function that puts back what was wired before.
func RegisterProjectOpener[F any](o ProjectOpener[F]) (restore func()) { return projectSeat.put(o) }

// WiredProjectOpener is the wired opener, or ErrNotRegistered.
func WiredProjectOpener[F any]() (ProjectOpener[F], error) {
	return seated[ProjectOpener[F]](&projectSeat, "the opener of the machine's projects")
}

// RegisterPhaseSeer wires p as the build's reader of a project's phase, and
// returns a function that puts back what was wired before.
func RegisterPhaseSeer[F any](p PhaseSeer[F]) (restore func()) { return phaseSeat.put(p) }

// WiredPhaseSeer is the wired reader of a phase, or ErrNotRegistered.
func WiredPhaseSeer[F any]() (PhaseSeer[F], error) {
	return seated[PhaseSeer[F]](&phaseSeat, "the reader of a project's phase")
}

// RegisterRunLogOpener wires o as the build's opener of run logs, and
// returns a function that puts back what was wired before.
func RegisterRunLogOpener[F, L any](o RunLogOpener[F, L]) (restore func()) { return runLogSeat.put(o) }

// WiredRunLogOpener is the wired opener of run logs, or ErrNotRegistered.
func WiredRunLogOpener[F, L any]() (RunLogOpener[F, L], error) {
	return seated[RunLogOpener[F, L]](&runLogSeat, "the run logs")
}
