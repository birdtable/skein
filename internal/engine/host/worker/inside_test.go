package worker

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// insides is the Workers whose worker is loop in this process, for fleets,
// each with its name in WHO and its crash log beside its roster.
func insides(s *said, loop func(context.Context, spec.Fleet) error, fleets ...spec.Fleet) spec.Workers {
	return spec.Workers{
		Loop:   loop,
		Env:    func(f spec.Fleet) []string { return []string{"WHO=" + f.Name} },
		Log:    func(f spec.Fleet) (string, error) { return filepath.Join(filepath.Dir(f.File), "crash.log"), nil },
		Fleets: func() ([]spec.Fleet, error) { return fleets, nil },
		Every:  20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	}
}

// Two fleets' loops run in this process, each with its own environment and
// folder. One panics: its stack is in its crash log and it is run again,
// and the other runs on, started once.
//
// What it costs when this fails: one fleet's panic ends the Engine, or a
// loop reads another fleet's environment and starts its agents there.
func TestAPanicInOneFleetsLoopInsideEndsNoOther(t *testing.T) {
	t.Parallel()
	dir, s := isolate.TempDir(t), newSaid()
	a, b := fleetIn(t, dir, "a"), fleetIn(t, dir, "b")
	var runs atomic.Int32
	inBackground(t, insides(s, func(ctx context.Context, f spec.Fleet) error {
		e, err := environ.From(ctx)
		if err != nil || !e.Carried() || e.Get("WHO") != f.Name || e.Dir() != filepath.Dir(f.File) {
			t.Errorf("%s runs as %q in %q (%v), want its own environment and folder", f.Name, e.Get("WHO"), e.Dir(), err)
		}
		if f.Name == "a" && runs.Add(1) == 1 {
			panic("boom")
		}
		<-ctx.Done()
		return nil
	}, a, b))
	until(t, s, nil, "a's loop run again", func() bool { return s.count("a's loop starts") == 2 && s.has("b's loop starts") })
	if !s.has("a's loop ended: panicked: boom") {
		t.Errorf("how a's loop ended was not said:\n%s", s)
	}
	if s.count("b's loop starts") != 1 || s.has("b's loop ended") {
		t.Errorf("b's loop did not run on:\n%s", s)
	}
	if log, err := os.ReadFile(filepath.Join(dir, "a", "crash.log")); err != nil || !strings.Contains(string(log), "boom") || !strings.Contains(string(log), "inside_test.go") {
		t.Errorf("a's crash log: %v, %q, want the panic with its stack", err, log)
	}
}

// A loop that does not return once it is told to end is left behind after
// its grace, named, and acts no more; the Engine's stop does not wait for it.
//
// What it costs when this fails: a hung loop keeps the Engine from ending,
// starts an agent after its fleet was let go, or is why a stop took its
// grace and nothing says so.
func TestALoopInsideThatDoesNotEndIsLeftAndActsNoMore(t *testing.T) {
	t.Parallel()
	s, hung, acted := newSaid(), make(chan struct{}), make(chan error, 1)
	w := insides(s, func(ctx context.Context, _ spec.Fleet) error {
		<-hung
		acted <- step.Act(ctx, func(context.Context) error { return nil })
		return nil
	}, fleetIn(t, isolate.TempDir(t), "a"))
	w.Grace = 20 * time.Millisecond
	stop := inBackground(t, w)
	until(t, s, nil, "a's loop", func() bool { return s.has("a's loop starts") })
	stop()
	close(hung)
	if !s.has("a's loop had not returned 20ms after it was told to end, and is left behind") {
		t.Errorf("the stop did not name the loop it left:\n%s", s)
	}
	if err := <-acted; !errors.Is(err, step.ErrLeft) {
		t.Errorf("an act of a loop that was left: %v, want it refused", err)
	}
}

// A loop that ends with an act of it still in flight is waited for a bound
// and no longer: its fleet is held and has no worker, listed anew or not,
// until the act has ended, and then has one again. Meanwhile another
// fleet's loop is started, and the Engine's stop does not wait.
//
// What it costs when this fails: one fleet's hung write and no fleet is
// taken on, let go or ended until the Engine is killed; or the fleet's next
// loop launches an agent that the last one is still launching.
func TestALoopInsideWithAStuckActHoldsItsFleetAlone(t *testing.T) {
	t.Parallel()
	dir, s := isolate.TempDir(t), newSaid()
	a, b := fleetIn(t, dir, "a"), fleetIn(t, dir, "b")
	var list atomic.Pointer[[]spec.Fleet]
	list.Store(&[]spec.Fleet{a})
	on, again := make(chan struct{}), make(chan struct{})
	defer close(again)
	var runs atomic.Int32
	w := insides(s, func(ctx context.Context, f spec.Fleet) error {
		stuck := on
		if n := runs.Add(1); f.Name == "a" && n == 1 || f.Name == "b" {
			if f.Name == "b" {
				stuck = again
			}
			acting := make(chan struct{})
			step.Go(ctx, func() {
				_ = step.Act(ctx, func(context.Context) error { close(acting); <-stuck; return nil }) // it is let in; its end is the case
			})
			<-acting
			if f.Name == "a" {
				panic("boom")
			}
		}
		<-ctx.Done()
		return nil
	}, a)
	w.Fleets = func() ([]spec.Fleet, error) { return *list.Load(), nil }
	w.Grace, w.Keeping = 20*time.Millisecond, &spec.KeepingBook{}
	held := func() bool {
		all := w.Keeping.All()
		return len(all) > 0 && all[0].Fleet == "a" && all[0].State == spec.KeepingHeld && all[0].Acting
	}
	stop := inBackground(t, w)
	until(t, s, nil, "a held", func() bool { return s.has("a has no loop until") && held() })
	list.Store(&[]spec.Fleet{b})
	until(t, s, nil, "a taken off and b taken on", func() bool { return s.has("a's loop is ended") && s.has("b's loop starts") })
	list.Store(&[]spec.Fleet{a, b})
	until(t, s, nil, "a listed anew and held", func() bool { return s.count("a has no loop until") == 2 && held() })
	if n := s.count("a's loop starts"); n != 1 {
		t.Errorf("a's loop was started %d times with an act of the first in flight:\n%s", n, s)
	}
	close(on)
	until(t, s, nil, "a's loop once the act ended", func() bool { return s.count("a's loop starts") == 2 && !held() })
	stop() // b's act is stuck still, and a stop that waited for it would never end
	if !s.has("b's loop is ended, and something it had begun has not") {
		t.Errorf("the stop did not say that b's act was left:\n%s", s)
	}
}

// What a stuck act is waited for past the grace is the grace again, within
// five seconds, and never the 0 that is no bound.
//
// What it costs when this fails: one stuck act and the Engine's stop waits
// out its whole grace twice, or for good.
func TestAStuckActIsWaitedForWithinABound(t *testing.T) {
	t.Parallel()
	for grace, want := range map[time.Duration]time.Duration{0: time.Millisecond, 2 * time.Second: 2 * time.Second, time.Minute: 5 * time.Second} {
		if got := stuckWait(grace); got != want {
			t.Errorf("with a grace of %s a stuck act is waited for %s, want %s", grace, got, want)
		}
	}
}

// A round past its limit in a loop inside the Engine ends that fleet's loop,
// left behind where the round never returns, with every goroutine's stack in
// the log, and the fleet has a loop again. Another fleet's loop runs on, and
// a round in time keeps when it finished. The round that was left can do
// nothing if it ever wakes.
//
// What it costs when this fails: one fleet's hung round ends the Engine and
// every fleet with it, or is never given up on and its fleet's agents are
// never started, stopped or told again.
func TestAHungRoundInsideEndsItsFleetsLoopAlone(t *testing.T) {
	t.Parallel()
	dir, s, state := isolate.TempDir(t), newSaid(), isolate.TempDir(t)
	a, b := fleetIn(t, dir, "a"), fleetIn(t, dir, "b")
	hung, acted := make(chan struct{}), make(chan error, 1)
	var log bytes.Buffer // a's loop alone writes it, and the test reads it after
	var runs atomic.Int32
	w := insides(s, func(ctx context.Context, f spec.Fleet) error {
		limit := time.Hour
		if f.Name == "a" && runs.Add(1) == 1 {
			limit = 20 * time.Millisecond
		}
		done := Rounds(ctx, state, f.Name, limit, &log)("the floor timer")
		if limit < time.Hour {
			<-hung // deaf to ctx
			acted <- step.Act(ctx, func(context.Context) error { return nil })
		}
		done()
		<-ctx.Done()
		return nil
	}, a, b)
	w.Grace = 20 * time.Millisecond
	// No line is said as a round is kept, so the list's readings wake the
	// wait for that.
	read := make(chan struct{}, 1)
	w.Fleets = func() ([]spec.Fleet, error) {
		select {
		case read <- struct{}{}:
		default:
		}
		return []spec.Fleet{a, b}, nil
	}
	stop := inBackground(t, w)
	until(t, s, nil, "a's loop run again", func() bool { return s.count("a's loop starts") == 2 && s.has("b's loop starts") })
	if !s.has("a's loop ended: the step ran past its limit and was left behind (a's round (the floor timer) ran past engine.round_limit, 20ms)") {
		t.Errorf("why a's loop ended was not said:\n%s", s)
	}
	close(hung) // the round left wakes beside the fleet's new loop
	select {
	case err := <-acted:
		if !errors.Is(err, step.ErrLeft) {
			t.Errorf("an act of the round that was left, its fleet's next loop running: %v, want it refused", err)
		}
	case <-time.After(time.Minute):
		t.Fatalf("the round that was left did not act within a minute of waking:\n%s", s)
	}
	if s.count("b's loop starts") != 1 || s.has("b's loop ended") {
		t.Errorf("b's loop did not run on:\n%s", s)
	}
	// A loop not back within the grace is left behind, and may not have kept
	// its round yet, so each round in time is kept before the stop.
	until(t, s, read, "a's and b's rounds kept", func() bool {
		for _, fleet := range []string{"a", "b"} {
			if at, err := LastRound(state, fleet); err != nil || at.IsZero() {
				return false
			}
		}
		return true
	})
	stop()
	if !strings.Contains(log.String(), "this fleet's loop ends") || !strings.Contains(log.String(), "inside_test.go") {
		t.Errorf("the log holds no stacks:\n%s", log.String())
	}
	if at, err := LastRound(state, "b"); err != nil || at.IsZero() {
		t.Errorf("b's round is kept as finished at %v, %v", at, err)
	}
}

// After a stop of the Engine's own, the first worker of each fleet it kept
// is told when that was; its next, one of a fleet it does not keep, and one of
// a fleet handed over since are not.
//
// What it costs when this fails: a fleet whose loop crashed, or that a person
// just handed over, is not read until something moves.
func TestOnlyTheFirstWorkerSinceARestIsToldOfIt(t *testing.T) {
	t.Parallel()
	dir, s := isolate.TempDir(t), newSaid()
	kept, not, later := fleetIn(t, dir, "kept"), fleetIn(t, dir, "not"), fleetIn(t, dir, "later")
	kept.Kept, later.Kept = true, true
	var list atomic.Pointer[[]spec.Fleet]
	list.Store(&[]spec.Fleet{kept, not})
	at := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	told := make(chan string, 8)
	w := insides(s, func(ctx context.Context, f spec.Fleet) error {
		told <- f.Name + " " + f.RestedAt.Format(time.TimeOnly)
		if !f.RestedAt.IsZero() {
			return errors.New("it ends once")
		}
		<-ctx.Done()
		return nil
	})
	w.Fleets, w.RestedAt = func() ([]spec.Fleet, error) { return *list.Load(), nil }, at
	inBackground(t, w)
	got := []string{<-told, <-told, <-told}
	list.Store(&[]spec.Fleet{kept, not, later})
	got = append(got, <-told)
	slices.Sort(got[:3])
	if want := []string{"kept 00:00:00", "kept 03:00:00", "not 00:00:00", "later 00:00:00"}; !slices.Equal(got, want) {
		t.Errorf("the workers were told %q, want %q", got, want)
	}
}

// As the Engine stops, it is told which fleets' workers have not ended, and
// how long each has: both, then the one that goes on, then none.
//
// What it costs when this fails: skein engine stop can't say what it waits
// for, or gives up on an Engine that is ending as it was told.
func TestAStopTellsWhichWorkersHaveNotEnded(t *testing.T) {
	t.Parallel()
	dir, s := isolate.TempDir(t), newSaid()
	both, one := make(chan struct{}), make(chan struct{})
	w := insides(s, func(ctx context.Context, f spec.Fleet) error {
		<-ctx.Done()
		<-both
		if f.Name == "a" { // the first by name ends last
			<-one
		}
		return nil
	}, fleetIn(t, dir, "a"), fleetIn(t, dir, "b"))
	var told []string
	w.Ending = func(fleets []string, within time.Duration) {
		told = append(told, strings.Join(fleets, " "))
		if want := w.Grace + stuckWait(w.Grace); within != want && len(fleets) > 0 || within != 0 && len(fleets) == 0 {
			t.Errorf("each has %s to end, want %s", within, want)
		}
		switch len(told) {
		case 1:
			close(both)
		case 2:
			close(one)
		}
	}
	stop := inBackground(t, w)
	until(t, s, nil, "both loops", func() bool { return s.has("a's loop starts") && s.has("b's loop starts") })
	stop()
	if got := strings.Join(told, ", "); got != "a b, a, " {
		t.Errorf("told %q, want both, then a, then none", got)
	}
}

// A stop that comes while a fleet taken off the list has a loop that has not
// ended tells that fleet as one it waits for, then none.
//
// What it costs when this fails: skein engine stop --pause-first, whose last
// pause has the Engine let the fleet go, gives up on an Engine that is ending
// as it was told, saying only that a process holds its lock.
func TestAStopTellsOfAFleetLetGoWhoseLoopHasNotEnded(t *testing.T) {
	t.Parallel()
	dir, s := isolate.TempDir(t), newSaid()
	ending := make(chan struct{})
	w := insides(s, func(ctx context.Context, _ spec.Fleet) error {
		<-ctx.Done()
		<-ending
		return nil
	})
	var list atomic.Pointer[[]spec.Fleet]
	list.Store(&[]spec.Fleet{fleetIn(t, dir, "a")})
	w.Fleets = func() ([]spec.Fleet, error) { return *list.Load(), nil }
	w.Grace = 2 * time.Second // what the loop is left behind after, where the stop tells nobody of it
	var told []string
	w.Ending = func(fleets []string, _ time.Duration) {
		told = append(told, strings.Join(fleets, " "))
		if len(told) == 1 {
			close(ending)
		}
	}
	stop := inBackground(t, w)
	until(t, s, nil, "a's loop", func() bool { return s.has("a's loop starts") })
	list.Store(&[]spec.Fleet{})
	until(t, s, nil, "a off the list", func() bool { return s.has("a is off the list") })
	stop()
	if got := strings.Join(told, ", "); got != "a, " {
		t.Errorf("told %q, want a, then none", got)
	}
}
