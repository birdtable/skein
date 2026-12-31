package process

// What of the fleets needs the engine: a live session, a start that waits
// and a timer that starts, wakes or retries an agent.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// needRows are a fleet database's rows that can need the engine.
type needRows interface {
	hostRows
	spec.BindingLister
	Queued(ctx context.Context, project string) ([]spec.Queued, error)
	HeldStarts(ctx context.Context, project, machine string) ([]spec.HostQueued, error)
}

// fleetsNeed is the reason the machine's fleets give: each fleet owned, then
// each other the machine knows, whose hooks ask this engine too. alive reads
// the process table.
func (f *Fleets) fleetsNeed(alive spec.Liveness) reasonToStay {
	if alive == nil {
		alive = func(int, string) spec.Tri { return spec.Unread }
	}
	return func(ctx context.Context) (string, error) {
		owned, known, err := f.known(ctx)
		if err != nil {
			return "", err
		}
		for _, name := range owned {
			if why, err := f.fleetNeeds(ctx, name, true, alive); err != nil || why != "" {
				return why, err
			}
		}
		for _, name := range known {
			if why, err := f.fleetNeeds(ctx, name, false, alive); err != nil || why != "" {
				return why, err
			}
		}
		return "", nil
	}
}

// known is the fleets owned, by name, and the others the machine has
// registered or whose database is open here, those open first.
func (f *Fleets) known(ctx context.Context) (owned, others []string, err error) {
	f.mu.Lock()
	owned = slices.Sorted(maps.Keys(f.owned))
	open := slices.Sorted(maps.Keys(f.dbs))
	registry, registers := f.machine.(spec.ProjectRows)
	f.mu.Unlock()
	seen := map[string]bool{}
	for _, name := range owned {
		seen[name] = true
	}
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			others = append(others, name)
		}
	}
	for _, name := range open {
		add(name)
	}
	if registers {
		all, err := registry.Projects(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("the fleets this machine knows: %w", err)
		}
		for _, p := range all {
			add(p.Name)
		}
	}
	return owned, others, nil
}

// fleetNeeds is why the fleet name needs the engine. Its database is opened
// where it is closed, since the clock fires no timer of a closed one, and
// held open while it is read (idle.go). Nothing here acts on the rows of a
// fleet not owned, so of one its sessions alone are read.
func (f *Fleets) fleetNeeds(ctx context.Context, name string, owned bool, alive spec.Liveness) (string, error) {
	f.copying.RLock()
	defer f.copying.RUnlock()
	db, err := f.peek(name)
	if err != nil {
		return "", fmt.Errorf("%s's database: %w", name, err)
	}
	if db == nil {
		return "", nil
	}
	rows, ok := db.(needRows)
	if !ok {
		return "", fmt.Errorf("%s's database: %w", name, errors.New("it does not say what waits there"))
	}
	agents, err := f.memory(name).AgentStates(ctx, rows, name)
	if err != nil {
		return "", fmt.Errorf("%s's agents: %w", name, err)
	}
	agents = slices.DeleteFunc(slices.Clone(agents), func(a spec.AgentState) bool { return a.Machine != f.host })
	if why, err := sessionNeeds(ctx, f.memory(name), rows, name, agents, alive); err != nil || why != "" || !owned {
		return why, err
	}
	if why := agentNeeds(agents, name); why != "" {
		return why, nil
	}
	if why, err := f.startNeeds(ctx, rows, name); err != nil || why != "" {
		return why, err
	}
	if why, err := f.timerNeeds(ctx, rows, name); err != nil || why != "" {
		return why, err
	}
	return f.roundNeeds(agents, name), nil
}

// peek is the fleet name's database, opened where it is closed, and nil
// where it never had one. It is no use of it.
func (f *Fleets) peek(name string) (FleetDatabase, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if db, ok := f.dbs[name]; ok {
		return db, nil
	}
	if f.open == nil || f.has == nil {
		return nil, nil
	}
	has, err := f.has(name)
	if err != nil || !has {
		return nil, err
	}
	return f.openOne(name)
}

// sessionNeeds is a session of the fleet whose process runs, or may: a
// binding is never taken out, so one that names no process may run until
// agents, this machine's rows, say its agent parked or stopped since.
func sessionNeeds(ctx context.Context, m *memory, rows needRows, name string, agents []spec.AgentState, alive spec.Liveness) (string, error) {
	bound, err := m.Bindings(ctx, rows, name)
	if err != nil {
		return "", fmt.Errorf("%s's sessions: %w", name, err)
	}
	for _, b := range bound {
		if b.PID == nil || *b.PID <= 0 {
			if !slices.ContainsFunc(agents, func(a spec.AgentState) bool {
				return a.Agent == b.Agent && a.State != spec.AgentRunning && !a.Since.Before(b.At)
			}) {
				return fmt.Sprintf("whether %s's %s runs is unread: its session names no process", name, b.Agent), nil
			}
			continue
		}
		switch alive(*b.PID, b.PIDStart) {
		case spec.Yes:
			return fmt.Sprintf("%s's %s runs", name, b.Agent), nil
		case spec.Unread:
			return fmt.Sprintf("whether %s's %s runs is unread", name, b.Agent), nil
		case spec.No:
		}
	}
	return "", nil
}

// agentNeeds is one of agents, the fleet's on this machine, that runs, or is
// parked with a wake to come.
func agentNeeds(agents []spec.AgentState, name string) string {
	for _, a := range agents {
		switch {
		case a.State == spec.AgentRunning:
			return fmt.Sprintf("%s's %s runs", name, a.Agent)
		case !a.Wake.IsZero():
			return fmt.Sprintf("%s's %s is to be woken", name, a.Agent)
		}
	}
	return ""
}

// roundNeeds is what the fleet's worker would still do by itself, as its
// last round said: a start that waits, or an agent that fell and is
// started again later. A round that failed, or none since one of agents
// last changed, says nothing of it, which is unread.
func (f *Fleets) roundNeeds(agents []spec.AgentState, name string) string {
	if f.lastRound == nil {
		return ""
	}
	last, ok := f.lastRound(name)
	switch {
	case !ok:
		return name + "'s first round is not done"
	case last.Failed != "":
		return name + "'s last round failed: " + last.Failed
	case slices.ContainsFunc(agents, func(a spec.AgentState) bool { return a.Since.After(last.At) }):
		return name + " changed since its last round"
	case last.Waits != "":
		return name + ": " + last.Waits
	}
	return ""
}

// startNeeds is a start of the fleet that waits for this machine: in its
// queue, or held by its Host.
func (f *Fleets) startNeeds(ctx context.Context, rows needRows, name string) (string, error) {
	queued, err := rows.Queued(ctx, name)
	if err != nil {
		return "", fmt.Errorf("%s's queue: %w", name, err)
	}
	for _, q := range queued {
		if (q.State == spec.QueueWaiting || q.State == spec.QueueHeld) && (q.Machine == "" || q.Machine == f.host) {
			return fmt.Sprintf("%s's %s waits to %s", name, q.Agent, q.Action), nil
		}
	}
	held, err := rows.HeldStarts(ctx, name, f.host)
	if err != nil {
		return "", fmt.Errorf("%s's held starts: %w", name, err)
	}
	if len(held) > 0 {
		return fmt.Sprintf("%s's %s waits to start, for %s", name, held[0].Agent, held[0].WaitsFor), nil
	}
	return "", nil
}

// timerNeeds is a timer that starts, wakes or retries an agent of the
// fleet. A park and a ttl to come act on a session, which needs the engine
// by itself while it lives.
func (f *Fleets) timerNeeds(ctx context.Context, rows needRows, name string) (string, error) {
	timers, err := rows.HostTimers(ctx, name, f.host)
	if err != nil {
		return "", fmt.Errorf("%s's timers: %w", name, err)
	}
	for _, t := range timers {
		if t.Kind != spec.TimerParkIdle && t.Kind != spec.TimerTTL {
			return fmt.Sprintf("%s's %s has a %s timer", name, t.Agent, t.Kind), nil
		}
	}
	return "", nil
}
