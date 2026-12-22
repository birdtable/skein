package process

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// needDB is a fleet's database that keeps what can need the engine.
type needDB struct {
	timedDB
	bindings []spec.Binding
	queued   []spec.Queued
	held     []spec.HostQueued
	unread   error
}

func (d *needDB) Bindings(context.Context, string) ([]spec.Binding, error) {
	return d.bindings, d.unread
}
func (d *needDB) Queued(context.Context, string) ([]spec.Queued, error) { return d.queued, nil }
func (d *needDB) HeldStarts(context.Context, string, string) ([]spec.HostQueued, error) {
	return d.held, nil
}
func (d *needDB) AgentStates(context.Context, string) ([]spec.AgentState, error) {
	return d.agents, nil
}

// needs is opened, whose fleets are the databases given by name.
type needs struct {
	*opened
	dbs map[string]*needDB
}

func (n needs) Has(name string) (bool, error) { return n.dbs[name] != nil, nil }

func (n needs) Fleet(_ context.Context, name string) (FleetDatabase, error) {
	n.say("open " + name)
	return n.dbs[name], nil
}

// A live session, a start that waits and a timer that starts, wakes or
// retries an agent each need the engine, in a fleet it owns whose database
// is closed; of a fleet it only knows, a live session alone. An agent
// parked or stopped with nothing pending, a park or a ttl to come, a
// session whose process ended and another machine's agent do not.
//
// What it costs when this fails: the engine leaves a live session, which
// then has every tool call refused, or a start held for an account's reset
// at 03:00 never happens; or a parked team keeps it running for good.
func TestWhatOfAFleetNeedsTheEngine(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	live, gone, unread := 11, 12, 13
	timer := func(kind string) *needDB {
		return &needDB{timedDB: timedDB{timers: []spec.HostTimer{{Project: "acme", Machine: "box", Agent: "hub", Kind: kind, FiresAt: at.Add(time.Hour)}}}}
	}
	agent := func(machine, state string, wake time.Time) *needDB {
		return &needDB{timedDB: timedDB{agents: []spec.AgentState{{Project: "acme", Agent: "hub", Machine: machine, State: state, Wake: wake}}}}
	}
	bound := func(pid *int) *needDB {
		return &needDB{bindings: []spec.Binding{{Project: "acme", Agent: "hub", PID: pid}}}
	}
	for _, c := range []struct {
		name string
		db   *needDB
		want string // what the reason holds, "" for none
	}{
		{"nothing", &needDB{}, ""},
		{"a session whose process runs", bound(&live), "acme's hub runs"},
		{"a session whose process ended", bound(&gone), ""},
		{"a session whose process is unread", bound(&unread), "whether acme's hub runs is unread"},
		{"a session with no process named", bound(nil), ""},
		{"an agent that runs", agent("box", spec.AgentRunning, time.Time{}), "acme's hub runs"},
		{"another machine's agent", agent("other", spec.AgentRunning, time.Time{}), ""},
		{"a parked agent", agent("box", spec.AgentParked, time.Time{}), ""},
		{"a parked agent with a wake", agent("box", spec.AgentParked, at.Add(time.Hour)), "acme's hub is to be woken"},
		{"a stopped agent", agent("box", spec.AgentStopped, time.Time{}), ""},
		{"a start in the queue", &needDB{queued: []spec.Queued{{Agent: "hub", Action: spec.QueueStart, State: spec.QueueWaiting}}}, "acme's hub waits to start"},
		{"a start the Host holds", &needDB{held: []spec.HostQueued{{Agent: "hub", WaitsFor: "memory"}}}, "acme's hub waits to start"},
		{"another machine's start", &needDB{queued: []spec.Queued{{Agent: "hub", Action: spec.QueueStart, Machine: "other", State: spec.QueueWaiting}}}, ""},
		{"a start already sent", &needDB{queued: []spec.Queued{{Agent: "hub", Action: spec.QueueStart, State: spec.QueueSent}}}, ""},
		{"a wake", timer(spec.TimerWake), "acme's hub has a wake timer"},
		{"a restart after a fall", timer(spec.TimerCrashPause), "acme's hub has a crash_pause timer"},
		{"a park to come", timer(spec.TimerParkIdle), ""},
		{"a ttl", timer(spec.TimerTTL), ""},
		{"bindings that can't be read", &needDB{unread: errors.New("the disk is away")}, "acme's sessions: the disk is away"},
	} {
		for _, owned := range []bool{true, false} {
			o := &opened{}
			c.db.closer = closer{o: o, name: "acme"}
			fl := NewFleets(func() time.Time { return at })
			fl.host = "box"
			fl.Opens(t.Context(), needs{opened: o, dbs: map[string]*needDB{"acme": c.db}})
			m := &machineDB{o: o, name: "machine"}
			fl.machine = m
			if err := m.PutProject(t.Context(), spec.ProjectEntry{Name: "acme", File: "/acme/skein.toml", Registered: at}); err != nil {
				t.Fatal(err)
			}
			if owned {
				fl.owned["acme"] = spec.EngineFleet{Name: "acme", File: "/acme/skein.toml"}
			}
			alive := func(pid int, _ string) spec.Tri {
				return map[int]spec.Tri{live: spec.Yes, gone: spec.No}[pid]
			}
			got := heldUp(t.Context(), []reasonToStay{fl.fleetsNeed(alive)})
			want := c.want
			if !owned && c.db.bindings == nil && c.db.unread == nil {
				want = "" // nothing here acts on the rows of a fleet not owned: its sessions alone need the engine
			}
			if (want == "") != (got == "") || !strings.Contains(got, want) {
				t.Errorf("%s, owned %v: %q, want %q", c.name, owned, got, want)
			}
		}
	}
}
