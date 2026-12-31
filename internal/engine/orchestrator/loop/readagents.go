package loop

// The read a round makes for an event: the agents it named, and no other.
// The rest of the world is the last round's. What the plan takes from a
// ledger, a roster or a list the fleet has one of is read as a whole read
// has it; what costs a call an agent (the launcher's word on its session,
// its status, its folder) is read for the named agents alone.

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// among is the agents a read is of, and the others as the read before had
// them, by name.
type among struct {
	names []string
	was   map[string]plan.Agent
}

// ReadAgents is Read of names alone, everything else taken from was, the
// crew of the round before. It is false, and the crew is to be read whole,
// there are no names, or where was cannot stand in for the rest: it was read
// under another config or left something unread (R5), a name is no roster
// agent's, or the
// launcher could not list what it holds.
func (c *Crew) ReadAgents(ctx context.Context, h Host, was *Crew, names []string) bool {
	if len(names) == 0 || was == nil || was.ReadAt.IsZero() || was.Tree != c.Tree || was.NotWhole(c.Mark) != "" || !c.declares(names) {
		return false
	}
	defer c.readNotesOnce()()
	c.among = &among{names: names, was: map[string]plan.Agent{}}
	defer func() { c.among = nil }()
	for _, a := range was.Agents {
		c.among.was[a.Name] = a
	}
	w, _ := c.begin(ctx, h)
	if w.Unread != "" {
		return false
	}
	for _, a := range was.Agents {
		if a.Instance {
			c.Agents = append(c.Agents, a)
		}
	}
	one, ok := c.readNamed(ctx, h, was, names)
	if !ok {
		return false
	}
	w.Observed = make(map[string]plan.Observed, len(was.World.Observed))
	for name, o := range was.World.Observed {
		if !slices.Contains(names, name) {
			o.Launching, o.Closed = false, false // marked again from now's starts and ledger
			w.Observed[name] = o
		}
	}
	// the list of what runs may name agents nobody asked the launcher of
	for _, name := range names {
		if o, ok := one.Observed[name]; ok {
			w.Observed[name] = o
		}
	}
	w.NoList, w.Boot, w.BootUnread = one.NoList, was.World.Boot, was.World.BootUnread
	if !one.Boot.IsZero() || one.BootUnread != "" {
		w.Boot, w.BootUnread = one.Boot, one.BootUnread
	}
	w.Fleet = c.recount(w.Observed, was.World, names)
	c.finish(ctx, &w, h)
	c.World.Context = h.LastContext
	c.ReadAt = was.ReadAt
	return true
}

// declares is whether c's roster declares each of names.
func (c *Crew) declares(names []string) bool {
	for _, n := range names {
		if _, ok := c.Roster.Agent(n); !ok {
			return false
		}
	}
	return true
}

// readNamed observes names alone: a crew of those agents, read as Read
// reads the fleet's. Its listing and its sessions are c's from then on.
func (c *Crew) readNamed(ctx context.Context, h Host, was *Crew, names []string) (plan.World, bool) {
	sub := *c
	sub.Agents = nil
	for _, a := range c.Agents {
		if slices.Contains(names, a.Name) {
			sub.Agents = append(sub.Agents, a)
		}
	}
	w := plan.World{Project: c.Roster.Project, Observed: map[string]plan.Observed{}}
	w.Fleet.ByTeam, w.Fleet.ByKind, w.Fleet.MachineBy = map[string]int{}, map[string]int{}, map[string]int{}
	w.Sweep.Restart, _ = c.Roster.SweepRestart()
	if !sub.holdNamed(ctx, &w, was, names) {
		return w, false
	}
	sub.observeStates(ctx, &w, h, nil)
	if w.Unread != "" {
		return w, false
	}
	sub.observeEnds(&w, h)
	sub.observeCrash(&w, h)                            // names' ends alone, which a whole read keeps
	sub.observeLive(context.WithoutCancel(ctx), &w, h) // its reads, of rows and at most a few folders, are bounded
	c.Reads, c.listed = sub.Reads, was.listed.with(sub.listed)
	return w, true
}

// holdNamed puts on w what the launcher holds of names: each session was
// held asked for by its handle, and the launcher listed once only where one
// was not held, or is not now, as it may have been started since under a
// handle of its own. false where that list could not be read.
func (c *Crew) holdNamed(ctx context.Context, w *plan.World, was *Crew, names []string) bool {
	var ask []spec.Handle
	var look []string
	for _, n := range names {
		if o, ok := was.World.Observed[n]; ok && o.Handle.Key != "" {
			ask = append(ask, o.Handle)
			continue
		}
		look = append(look, n)
	}
	for i, s := range c.States(ctx, ask) {
		if s.Err == nil && s.Hold.Is == spec.HoldGone {
			look = append(look, ask[i].Agent)
			continue
		}
		w.Observed[ask[i].Agent] = c.observedAs(ask[i], s)
	}
	if len(look) == 0 {
		return true
	}
	held, err := c.Held(ctx)
	if err != nil {
		return false
	}
	held = slices.DeleteFunc(held, func(h spec.Handle) bool { return !slices.Contains(look, h.Agent) })
	for i, s := range c.States(ctx, held) {
		w.Observed[held[i].Agent] = c.observedAs(held[i], s)
	}
	return true
}

// recount is the fleet's count with observed in place of was's: the
// project's from every agent in it, and the machine's moved by what names
// moved, since every other session on the machine stands as was read it.
// A start asks both again from the launcher as it launches (R4).
func (c *Crew) recount(observed map[string]plan.Observed, was plan.World, names []string) contract.Fleet {
	f := contract.Fleet{ByTeam: map[string]int{}, ByKind: map[string]int{}, Machine: was.Fleet.Machine, MachineBy: counts(was.Fleet.MachineBy)}
	by := make(map[string]plan.Agent, len(c.Agents))
	for _, a := range c.Agents {
		by[a.Name] = a
	}
	for name, o := range observed {
		if !holds(o) && !outside(o) {
			continue
		}
		kind, team := name, ""
		if a, ok := by[name]; ok {
			kind, team = a.Kind, a.Team
		}
		f.Running++
		f.ByKind[kind]++
		if team != "" {
			f.ByTeam[team]++
		}
	}
	for _, n := range names {
		moved := count(holds(observed[n])) - count(holds(was.Observed[n]))
		f.Machine += moved
		f.MachineBy[c.Roster.Project] += moved
	}
	return f
}

// holds is whether o is a session the launcher holds alive, or could not
// say of, which is counted as held.
func holds(o plan.Observed) bool { return o.Held && !o.Dead }

// outside is whether o runs in no launcher of skein's, a seat all the same.
func outside(o plan.Observed) bool { return !o.Held && !o.Dead && o.State.Running() }

// count is 1 for true.
func count(is bool) int {
	if is {
		return 1
	}
	return 0
}

// with is l with each agent of now in place of its own, and what now left
// unread.
func (l Listing) with(now Listing) Listing {
	agents := slices.Clone(l.Agents)
	for _, a := range now.Agents {
		if i := slices.IndexFunc(agents, func(b Seen) bool { return b.Name == a.Name }); i >= 0 {
			agents[i] = a
		} else {
			agents = append(agents, a)
		}
	}
	now.Agents = agents
	return now
}

// KeepRead keeps c's world for the commands between rounds, as Read does,
// dated by its oldest reading.
func (c *Crew) KeepRead() {
	if c.Watching && c.Mark.Taken() {
		c.keepWorld()
	}
}
