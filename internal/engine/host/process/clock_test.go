package process

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// timedDB is a fleet's database that keeps host_timers and agent_state in
// memory.
type timedDB struct {
	fleetDB
	mu     sync.Mutex
	timers []spec.HostTimer
	agents []spec.AgentState
	reads  int                // how many times the timers were read
	tell   func([]spec.Moved) // the engine's, told each commit
}

func (d *timedDB) Announce(tell func([]spec.Moved)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tell = tell
}

// committed tells the engine a write to host_timers committed, as the
// store's writer does, before the write's caller is answered.
func (d *timedDB) committed() {
	d.mu.Lock()
	tell := d.tell
	d.mu.Unlock()
	if tell != nil {
		tell([]spec.Moved{{Table: spec.MovedHostTimers}})
	}
}

func (d *timedDB) read() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reads
}

func (d *timedDB) PutHostTimer(_ context.Context, t spec.HostTimer) error {
	defer d.committed()
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, o := range d.timers {
		if o.Agent == t.Agent && o.Kind == t.Kind && o.Ref == t.Ref {
			d.timers[i] = t
			return nil
		}
	}
	d.timers = append(d.timers, t)
	return nil
}

func (d *timedDB) HostTimers(_ context.Context, project, machine string) ([]spec.HostTimer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads++
	var out []spec.HostTimer
	for _, t := range d.timers {
		if t.Project == project && t.Machine == machine {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b spec.HostTimer) int { return a.FiresAt.Compare(b.FiresAt) }) // the first due first
	return out, nil
}

func (d *timedDB) DropHostTimer(_ context.Context, _, _, agent, kind, ref string) error {
	defer d.committed()
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, t := range d.timers {
		if t.Agent == agent && t.Kind == kind && t.Ref == ref {
			d.timers = append(d.timers[:i], d.timers[i+1:]...)
			return nil
		}
	}
	return nil
}

func (d *timedDB) AgentStates(context.Context, string) ([]spec.AgentState, error) {
	return d.agents, nil
}

// holder takes the timers handed to it, as the Engine's holder for a
// fleet's worker would.
type holder struct{ took []string }

func (h *holder) Fired(_ context.Context, t spec.HostTimer) error {
	h.took = append(h.took, t.Agent+" "+t.Kind)
	return nil
}

// The clock fires each due timer by its kind's handler: a kind handed over
// through Hand is handed on every reading while its row is there and said
// once, late where it was due before the last tick; a delivery retry
// whose agent no longer runs is dropped by the Host's delivery; a kind
// with no handler is said once and kept; a timer not yet due is left.
//
// What it costs when this fails: a wake is never handed to the fleet's
// worker, a fired timer floods the engine's log, or a
// timer no one fires is lost.
func TestTheClockFiresEachTimerByItsKind(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	timer := func(agent, kind string, due time.Duration) spec.HostTimer {
		return spec.HostTimer{Project: "acme", Machine: "box", Agent: agent, Kind: kind, FiresAt: now.Add(due), SetAt: now.Add(-time.Hour)}
	}
	db := &timedDB{
		timers: []spec.HostTimer{timer("hub", spec.TimerWake, -time.Minute), timer("lead", spec.TimerParkIdle, -time.Second),
			timer("builder-2", spec.TimerDeliverRetry, 0), timer("newbie", spec.TimerTTL, time.Hour)},
		agents: []spec.AgentState{{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentParked, Seen: now}},
	}
	fl := NewFleets(func() time.Time { return now })
	fl.dbs["acme"] = db
	var lines []string
	h := &holder{}
	c := &clock{machine: "box", state: "/state", inbox: func(spec.InboxRows) spec.Inbox { return nil }, now: func() time.Time { return now },
		said: map[string]bool{}, told: map[string]bool{}, tells: map[string]bool{},
		say: func(format string, a ...any) { lines = append(lines, fmt.Sprintf(format, a...)) }, fires: map[string]TimerHandler{spec.TimerWake: Hand(h)}}

	c.fire(t.Context(), fl)
	c.fire(t.Context(), fl)
	want := []string{
		"acme: hub's wake timer fired 1m0s late: handed over to act on",
		"acme: lead's park_idle timer is due, and nothing on this machine fires that kind yet: it is kept",
		"acme: builder-2 no longer runs here: its next start delivers what waits",
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the clock said, over two ticks:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if strings.Join(h.took, ",") != "hub wake,hub wake" {
		t.Errorf("handed over: %v, want hub's wake on each tick", h.took)
	}
	left, _ := db.HostTimers(t.Context(), "acme", "box")
	var kinds []string
	for _, l := range left {
		kinds = append(kinds, l.Agent+" "+l.Kind)
	}
	if strings.Join(kinds, ",") != "hub wake,lead park_idle,newbie ttl" {
		t.Errorf("the timers left: %v", kinds)
	}
}

// The clock sleeps until a timer is due: with none set it reads nothing,
// one set while it sleeps fires at its time, one set sooner than the one it
// sleeps on fires first, a fleet opened with a timer already due fires at
// once, and a timer of a kind nothing fires keeps no one awake.
//
// What it costs when this fails: an idle engine reads every fleet's
// database every two seconds for as long as it runs, or a timer fires late
// or never.
func TestTheClockSleepsUntilATimerIsDue(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dbs := map[string]*timedDB{"acme": {}, "tidy": {}}
		f := NewFleets(time.Now)
		f.open = func(name string) (FleetDatabase, error) { return dbs[name], nil }
		open := func(name string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if _, err := f.openOne(name); err != nil {
				t.Error(err)
			}
		}
		timer := func(project, agent, kind string, in time.Duration) spec.HostTimer {
			return spec.HostTimer{Project: project, Machine: "box", Agent: agent, Kind: kind, FiresAt: time.Now().Add(in), SetAt: time.Now()}
		}
		put := func(o spec.HostTimer) {
			if err := dbs[o.Project].PutHostTimer(t.Context(), o); err != nil {
				t.Error(err)
			}
		}
		start := time.Now()
		var mu sync.Mutex
		var fired []string
		c := &clock{machine: "box", inbox: func(spec.InboxRows) spec.Inbox { return nil }, now: time.Now, say: func(string, ...any) {},
			said: map[string]bool{}, told: map[string]bool{}, tells: map[string]bool{},
			fires: map[string]TimerHandler{spec.TimerWake: func(ctx context.Context, project string, timers spec.HostTimers, o spec.HostTimer) (string, error) {
				mu.Lock()
				defer mu.Unlock()
				fired = append(fired, fmt.Sprintf("%s %s", o.Agent, time.Since(start)))
				return "woken", timers.DropHostTimer(ctx, project, o.Machine, o.Agent, o.Kind, o.Ref)
			}}}
		open("acme")
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); c.run(ctx, f) }()
		sleep := func(d time.Duration) {
			time.Sleep(d) //nolint:forbidigo // the synctest bubble's clock: no real time passes
			synctest.Wait()
		}
		quiet := func(what string) {
			t.Helper()
			before := dbs["acme"].read()
			sleep(time.Hour)
			if n := dbs["acme"].read() - before; n != 0 {
				t.Errorf("%s, the clock read the timers %d times in an hour, want none", what, n)
			}
		}
		synctest.Wait()
		quiet("with no timer set")

		put(timer("acme", "lead", spec.TimerWake, 10*time.Minute)) // at 1h10m
		sleep(time.Second)
		put(timer("acme", "hub", spec.TimerWake, 5*time.Second)) // at 1h0m6s
		sleep(20 * time.Minute)
		quiet("with every timer fired")

		put(timer("tidy", "builder-2", spec.TimerWake, -time.Minute))
		open("tidy") // at 2h20m1s
		put(timer("acme", "newbie", spec.TimerParkIdle, -time.Minute))
		sleep(time.Minute)
		quiet("with only a timer of a kind nothing fires")

		mu.Lock()
		defer mu.Unlock()
		if got, want := strings.Join(fired, ", "), "hub 1h0m6s, lead 1h10m0s, builder-2 2h20m1s"; got != want {
			t.Errorf("fired %s, want %s", got, want)
		}
		stop()
		<-done
	})
}
