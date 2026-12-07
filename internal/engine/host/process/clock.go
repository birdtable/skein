package process

// The Host's clock (HOST-8): every tick it reads the timers of each fleet
// the engine owns on this machine, host_timers, and fires those that are
// due. A timer read after it was due, as after a restart of the engine,
// fires late and says how late. Each kind is fired by the handler
// registered for it (Config.Timers): a delivery retry by the Host's
// delivery unless one is handed in, and a kind with no handler is said
// once and kept.

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/birdtable/skein/internal/engine/host/deliver"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// clockEvery is how often the clock reads the timers: the engine's tick.
const clockEvery = 2 * time.Second

// A TimerHandler fires t, a timer of fleet project that is due, with the
// fleet's timers, through which it drops t or sets it again: a timer it
// leaves as it was fires again on the next tick. It says what it did, as a
// line.
type TimerHandler func(ctx context.Context, project string, timers spec.HostTimers, t spec.HostTimer) (string, error)

// Hand is the handler of a kind fired by h: the timer is handed over on
// each tick while its row is there, and the one h hands it to drops it.
func Hand(h spec.HostFired) TimerHandler {
	return func(ctx context.Context, _ string, _ spec.HostTimers, t spec.HostTimer) (string, error) {
		if err := h.Fired(ctx, t); err != nil {
			return "", err
		}
		return "handed over to act on", nil
	}
}

// hostRows are a fleet database's rows the clock reads and writes.
type hostRows interface {
	spec.HostTimers
	AgentStates(ctx context.Context, project string) ([]spec.AgentState, error)
}

// A clock fires the Host's timers on Machine, the agents' notes in the
// state folder State's inboxes.
type clock struct {
	machine string
	state   string
	inbox   func(held spec.InboxRows) spec.Inbox
	now     func() time.Time
	say     func(format string, a ...any)
	said    map[string]bool // what was said once: a fleet's unread timers, a kind not fired
	fires   map[string]TimerHandler
	told    map[string]bool // each timer said fired on the last tick, by its key, due time and tries
	tells   map[string]bool // and on this one: a timer is said the first tick it fires, once
}

// run fires f's due timers every clockEvery until ctx ends.
func (c *clock) run(ctx context.Context, f *Fleets) {
	tick := time.NewTicker(clockEvery)
	defer tick.Stop()
	for {
		c.fire(ctx, f)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// fire fires each owned fleet's timers that are due now.
func (c *clock) fire(ctx context.Context, f *Fleets) {
	defer func() { c.told, c.tells = c.tells, map[string]bool{} }()
	for name, db := range f.databases() {
		rows, ok := db.(hostRows)
		if !ok {
			c.once(name+" rows", "%s's database keeps no Host's timers, so none of them fires", name)
			continue
		}
		timers, err := rows.HostTimers(ctx, name, c.machine)
		if err != nil {
			c.once(name+" read", "%s's timers on %s could not be read, so none fires until they can: %v", name, c.machine, err)
			continue
		}
		delete(c.said, name+" read")
		held, _ := db.(spec.InboxRows) //nolint:errcheck // a database with no inbox: its notes are refused by the inbox, by name
		d := deliver.Deliverer{Project: name, Machine: c.machine, State: c.state, Inbox: c.inbox(held), Timers: rows, Now: c.now,
			Agents: func(ctx context.Context) ([]spec.AgentState, error) { return rows.AgentStates(ctx, name) }}
		now := c.now()
		for _, t := range timers {
			if t.FiresAt.After(now) {
				break
			}
			c.one(ctx, d, t, now)
		}
	}
}

// one fires t, due by now, and says what it did.
func (c *clock) one(ctx context.Context, d deliver.Deliverer, t spec.HostTimer, now time.Time) {
	var line string
	var err error
	switch h, ok := c.fires[t.Kind]; {
	case ok:
		line, err = h(ctx, t.Project, d.Timers, t)
	case t.Kind == spec.TimerDeliverRetry:
		line, err = d.Retried(ctx, t)
	default:
		c.once(t.Project+" "+t.Kind, "%s: %s's %s timer is due, and nothing on this machine fires that kind yet: it is kept", t.Project, t.Agent, t.Kind)
		return
	}
	if err != nil {
		line = "it did not fire: " + err.Error()
	}
	key := fmt.Sprintf("%s/%s/%s/%s/%s %s %d", t.Project, t.Machine, t.Agent, t.Kind, t.Ref, t.FiresAt.Format(time.RFC3339Nano), t.Attempts)
	c.tells[key] = true
	if c.told[key] {
		return
	}
	if late := now.Sub(t.FiresAt); late > clockEvery {
		c.say("%s: %s's %s timer fired %s late: %s", t.Project, t.Agent, t.Kind, late.Round(time.Second), line)
		return
	}
	c.say("%s: %s", t.Project, line)
}

// once says a line the first time key is seen, and never again.
func (c *clock) once(key, format string, a ...any) {
	if c.said[key] {
		return
	}
	c.said[key] = true
	c.say(format, a...)
}

// databases are the owned fleets' open databases, by name, as they are now.
func (f *Fleets) databases() map[string]FleetDatabase {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.dbs)
}

// startClock runs the Host's clock over fl until ctx ends, where c hands
// in the machine, an inbox and the databases it fires from, saying nothing
// as it starts, so the socket's line is still the program's first;
// done closes once it has stopped, or at once where it does not run.
func startClock(ctx context.Context, c Config, fl *Fleets, now func() time.Time, done chan<- struct{}) {
	if !hostsHere(c) {
		close(done)
		return
	}
	say := c.Say
	if say == nil {
		say = func(string, ...any) {}
	}
	k := &clock{machine: c.Machine, state: c.State, inbox: c.Inbox, now: now, say: say, said: map[string]bool{}, told: map[string]bool{}, tells: map[string]bool{}, fires: maps.Clone(c.Timers)}
	go func() {
		defer close(done)
		k.run(ctx, fl)
	}()
}
