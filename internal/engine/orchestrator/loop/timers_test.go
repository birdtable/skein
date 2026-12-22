package loop

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// fired is what a set of timers fired, each as "agent rule at", at being
// the time since the test's start.
type fired struct {
	mu    sync.Mutex
	start time.Time
	got   []string
}

func (f *fired) fire(_ context.Context, c spec.Clocked) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, c.Agent+" "+c.Rule+" "+time.Since(f.start).String())
}

func (f *fired) want(t *testing.T, when string, want ...string) {
	t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.got, want) {
		t.Errorf("%s: fired %q, want %q", when, f.got, want)
	}
}

// pass lets d go by on the bubble's clock.
func pass(d time.Duration) { <-time.After(d) }

// running is a set of timers running in t's bubble, and what it fired.
func running(t *testing.T) (*Timers, *fired) {
	t.Helper()
	f, set := &fired{start: time.Now()}, NewTimers()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); set.Run(ctx, f.fire) }()
	t.Cleanup(func() { cancel(); <-done })
	return set, f
}

// Each clocked rule's timer fires once, at its time, naming its agent and
// its rule, and not before; one the agent moved past first, its next
// reading holding no such clock, never fires, and no other agent's timer is
// touched by that reading.
//
// What it costs when this fails: a rule that waits for time acts late or
// never once no round looks each minute, or acts on an agent that moved.
func TestEachClockedRuleFiresAtItsTimeAndIsCancelledWhenItsAgentMoves(t *testing.T) {
	t.Parallel()
	for i, rule := range spec.ClockedRules() {
		t.Run(rule, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				set, f := running(t)
				after := time.Duration(i+1) * time.Minute
				at := time.Now().Add(after)
				set.Set("plan", nil, []spec.Clocked{{Agent: "builder-1", Rule: rule, At: at}, {Agent: "builder-2", Rule: rule, At: at}})
				pass(after - time.Second)
				f.want(t, "a second early")
				set.Set("plan", []string{"builder-1"}, nil) // it moved: its reading holds no clock
				pass(time.Second)
				want := "builder-2 " + rule + " " + after.String()
				f.want(t, "at its time", want)
				pass(24 * time.Hour)
				f.want(t, "a day on", want)
			})
		})
	}
}

// A reading replaces only what its own source set: the plan's clocks of an
// agent stand when the watch's are set again. A timer set again for another
// time fires at the new one alone, an earlier one set while the set sleeps
// is not slept past, and one already due fires at once.
//
// What it costs when this fails: the watch's reading of an agent cancels its
// restart, or an event that moves a silence timer on leaves the old one.
func TestAReadingReplacesItsOwnSourcesTimersAlone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		in := func(d time.Duration, rule string) spec.Clocked {
			return spec.Clocked{Agent: "builder-1", Rule: rule, At: f.start.Add(d)}
		}
		set.Set("plan", nil, []spec.Clocked{in(30*time.Minute, spec.ClockRestart)})
		set.Set("watch", nil, []spec.Clocked{in(15*time.Minute, spec.ClockSilence)})
		pass(10 * time.Minute)
		set.Set("watch", []string{"builder-1"}, []spec.Clocked{in(25*time.Minute, spec.ClockSilence), in(12*time.Minute, spec.ClockNote)})
		pass(10 * time.Minute)
		f.want(t, "20m", "builder-1 note 12m0s")
		pass(20 * time.Minute)
		set.Set("watch", nil, []spec.Clocked{in(time.Minute, spec.ClockWait)})
		f.want(t, "40m", "builder-1 note 12m0s", "builder-1 silence 25m0s", "builder-1 restart 30m0s", "builder-1 wait 40m0s")
	})
}

// With no timer set, or none due, the set wakes at nothing: it holds no
// tick of its own.
//
// What it costs when this fails: an idle fleet's loop runs on a clock again.
func TestTimersAtRestWakeAtNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		if next := set.Next(); !next.IsZero() {
			t.Errorf("an empty set wakes at %s", next)
		}
		at := time.Now().Add(time.Hour)
		set.Set("plan", nil, []spec.Clocked{{Agent: "builder-1", Rule: spec.ClockStandDown, At: at}})
		if next := set.Next(); !next.Equal(at) {
			t.Errorf("one timer, and the set wakes at %s, want %s", next, at)
		}
		pass(time.Hour)
		f.want(t, "1h", "builder-1 stand_down 1h0m0s")
		if next := set.Next(); !next.IsZero() {
			t.Errorf("every timer fired, and the set wakes at %s", next)
		}
	})
}

// A reading's timers take the place of the last's, but for one put off
// since the reading began, and those of an agent it could not read.
//
// What it costs when this fails: an agent heard while a round read it is
// read again for a stall it is no longer near, or one unread list drops
// every timer of the fleet.
func TestAReadingLeavesWhatItDidNotSee(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		at := func(agent string, in time.Duration) spec.Clocked {
			return spec.Clocked{Agent: agent, Rule: spec.ClockSilence, At: f.start.Add(in)}
		}
		for _, name := range []string{"early", "gone", "unread"} {
			set.Later("watch", at(name, 10*time.Minute))
		}
		pass(time.Minute)
		began := time.Now()
		pass(time.Second)
		set.Later("watch", at("early", 16*time.Minute))
		set.Later("watch", at("new", 17*time.Minute))
		set.SetRead("watch", began, []string{"unread"}, []spec.Clocked{at("early", 12*time.Minute), at("other", 5*time.Minute)})
		pass(time.Hour)
		f.want(t, "the reading's, and what it did not see", "other silence 5m0s", "unread silence 10m0s", "early silence 16m0s", "new silence 17m0s")
	})
}
