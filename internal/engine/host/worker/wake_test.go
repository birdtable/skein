package worker

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A list that moves is read as it is told, not at the next Every: with an
// hour between readings a fleet listed has its worker started, and one
// taken off has it ended.
//
// What it costs when this fails: a fleet handed to the Engine waits up to a
// minute for its worker, or one taken back goes on for as long.
func TestAMovedListIsReadAtOnce(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var mu sync.Mutex
	var fleets []spec.Fleet
	moved := make(chan struct{}, 1)
	list := func(l ...spec.Fleet) {
		mu.Lock()
		defer mu.Unlock()
		fleets = l
		select {
		case moved <- struct{}{}:
		default: // a tell not taken yet stands for this one too
		}
	}
	s := newSaid()
	c, runs := standIns(t, dir, func() ([]spec.Fleet, error) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(fleets), nil
	}, s)
	c.Moved, c.Every = moved, time.Hour
	inBackground(t, c)
	list(fleetIn(t, dir, "b"))
	until(t, s, nil, "fleet b's worker, listed", func() bool { return s.has("b's worker starts") })
	list(fleetIn(t, dir, "d"))
	until(t, s, nil, "fleet b's worker ended and d's started", func() bool { return s.has("b's worker is ended") && s.has("d's worker starts") })
	if n := ran(runs, "b"); n > 1 {
		t.Errorf("fleet b's worker ran %d times, want once at most:\n%s", n, s)
	}
}

// A worker that ended while its fleet was off the list, and is not run
// again for that, is run again where the fleet is listed by then: its end
// is acted on, with an hour between readings and no move told.
//
// What it costs when this fails: a fleet taken back and handed over again
// as its worker ended has no worker until the next reading.
func TestAWorkersEndIsActedOnAtOnce(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	a := fleetIn(t, dir, "a") // its worker ends by itself
	var readings atomic.Int32
	s := newSaid()
	c, _ := standIns(t, dir, func() ([]spec.Fleet, error) {
		if readings.Add(1) == 2 { // the ended worker's own look, before it runs again
			return nil, nil
		}
		return []spec.Fleet{a}, nil
	}, s)
	c.Every = time.Hour
	inBackground(t, c)
	until(t, s, nil, "fleet a's worker started anew", func() bool {
		return s.has("a is off the list: its worker does not run again") && s.count("a's worker starts") >= 2
	})
}
