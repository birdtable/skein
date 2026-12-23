package worker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet whose worker is held, listed again as it was, stays held; the next
// Engine's pool runs its worker, whatever the last one held.
//
// What it costs when this fails: skein engine restart, the one command the
// app offers for a fleet skein stopped starting, starts nothing, and its
// queued agents wait for good.
func TestAHeldFleetRunsAgainUnderTheNextEngine(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var runs atomic.Int64
	acme := fleetIn(t, dir, "acme")
	acme.Kept = true
	read := make(chan struct{}, 1)
	engine := func(s *said) spec.Workers {
		return spec.Workers{
			Loop: func(context.Context, spec.Fleet) error { runs.Add(1); return errors.New("it dies") },
			Env:  func(spec.Fleet) []string { return nil },
			Fleets: func() ([]spec.Fleet, error) {
				select {
				case read <- struct{}{}:
				default:
				}
				return []spec.Fleet{acme}, nil
			},
			Every: 20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
			Most: 2, Window: time.Hour,
		}
	}
	s := newSaid()
	stop := inBackground(t, engine(s))
	until(t, s, read, "acme's worker held", func() bool { return s.count("held since") == 1 })
	for range 5 {
		<-read // listed again, as it was
	}
	if got := runs.Load(); got != 2 {
		t.Fatalf("listed again, acme's held worker ran %d times, want its 2 before it was held:\n%s", got, s)
	}
	stop()
	next := newSaid()
	inBackground(t, engine(next))
	until(t, next, read, "acme's worker run by the next Engine", func() bool { return runs.Load() > 2 })
}
