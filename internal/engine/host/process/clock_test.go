package process

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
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
}

func (d *timedDB) PutHostTimer(_ context.Context, t spec.HostTimer) error {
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
	var out []spec.HostTimer
	for _, t := range d.timers {
		if t.Project == project && t.Machine == machine {
			out = append(out, t)
		}
	}
	return out, nil
}

func (d *timedDB) DropHostTimer(_ context.Context, _, _, agent, kind, ref string) error {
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
// through Hand is handed on every tick while its row is there and said
// once, late where it was due before the last tick; a delivery retry
// whose agent no longer runs is dropped by the Host's delivery; a kind
// with no handler is said once and kept; a timer not yet due is left.
//
// What it costs when this fails: a wake is never handed to the fleet's
// worker, a fired timer floods the engine's log every two seconds, or a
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
