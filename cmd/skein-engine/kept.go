package main

// What the Engine asks a fleet's database again and again, and few commits
// move: its bindings, its agents' rows and what a screen shows of them, its
// held notes, launches, started configs and holds. Each list is held here from
// its first read, and an ask about one agent is answered from the fleet's
// list, so what a round asks does not grow with its agents. The Engine is the
// database's only writer: a write of its own drops what it may have moved
// before its caller is answered (stored), skein-database's stream drops what
// any commit moved (Moved), and a restore drops all of it (Reopen). A read
// that failed is never held.

import (
	"context"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// kept is what is held of one fleet's database.
type kept struct {
	bindings heldRows[spec.Binding]
	agents   heldRows[spec.AgentState]
	shown    heldRows[spec.AgentShown]
	notes    heldRows[spec.HeldNote]
	launches heldRows[spec.Launch]
	configs  heldRows[spec.ConfigRow]
	holds    heldRows[spec.StopHold]
}

// tables are the lists held, each by the table whose moves drop it.
func (k *kept) tables() map[string]interface{ drop() } {
	return map[string]interface{ drop() }{
		spec.MovedBindings: &k.bindings, spec.MovedAgentStates: &k.agents, spec.MovedAgentShown: &k.shown,
		spec.MovedInbox: &k.notes, spec.MovedLaunches: &k.launches, spec.MovedConfigs: &k.configs, spec.MovedHolds: &k.holds,
	}
}

func (k *kept) dropAll() {
	for _, h := range k.tables() {
		h.drop()
	}
}

// movedBy is the held tables each write may move. A write it does not name may
// move any of them.
//
//nolint:gochecknoglobals // a table, read only
var movedBy = map[string][]string{
	"DropHostTimer": {}, "PutFacts": {}, "PutHostTimer": {}, "PutTimer": {},
	"EndSession": {spec.MovedAgentStates}, "PutAgentRound": {spec.MovedAgentStates}, "PutAgentState": {spec.MovedAgentStates},
	"PutEvent": {spec.MovedAgentStates}, "PutEventLater": {spec.MovedAgentStates}, "RecordLine": {spec.MovedAgentStates},
	"SeeAgent":  {spec.MovedAgentStates},
	"DropShown": {spec.MovedAgentShown}, "ShowAgents": {spec.MovedAgentShown},
	"DropNotes": {spec.MovedInbox}, "HandNotes": {spec.MovedInbox}, "HoldNote": {spec.MovedInbox},
	"PutLaunch":   {spec.MovedLaunches},
	"MoveConfigs": {spec.MovedConfigs}, "PutConfig": {spec.MovedConfigs},
	"PutHolds": {spec.MovedHolds}, "ReleaseHolds": {spec.MovedHolds},
}

// stored drops what the write named write may have moved.
func (k *kept) stored(write string) {
	moved, known := movedBy[write]
	if !known {
		k.dropAll()
		return
	}
	tables := k.tables()
	for _, t := range moved {
		tables[t].drop()
	}
}

// Moved drops what a commit moved.
func (f *fleetDatabase) Moved(moved []spec.Moved) {
	tables := f.kept.tables()
	for _, m := range moved {
		if h, ok := tables[m.Table]; ok {
			h.drop()
		}
	}
}

// Reopen is the database's, everything held of the one before dropped first,
// so nothing read before a restore decides anything after it.
func (f *fleetDatabase) Reopen() {
	f.kept.dropAll()
	f.database.Reopen()
}

// Bindings is the client's, as held.
func (f *fleetDatabase) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	return cloned(f.bindings(ctx, project))
}

func (f *fleetDatabase) bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	return f.kept.bindings.read(project, func() ([]spec.Binding, error) { return f.Client.Bindings(ctx, project) })
}

// Binding is the client's, from the fleet's bindings. Where they can't be
// listed the one is asked for.
func (f *fleetDatabase) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	all, err := f.bindings(ctx, project)
	if err != nil {
		return f.Client.Binding(ctx, project, agent)
	}
	b, ok := first(all, func(b spec.Binding) bool { return b.Agent == agent })
	if !ok {
		return spec.Binding{}, spec.ErrNoBinding
	}
	if b.PID != nil {
		b.PID = new(*b.PID)
	}
	return b, nil
}

// AgentStates is the client's, as held.
func (f *fleetDatabase) AgentStates(ctx context.Context, project string) ([]spec.AgentState, error) {
	return cloned(f.kept.agents.read(project, func() ([]spec.AgentState, error) { return f.Client.AgentStates(ctx, project) }))
}

// AgentsShown is the client's, as held. What its values point to is held too,
// so it is read and never changed.
func (f *fleetDatabase) AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error) {
	return cloned(f.kept.shown.read(project, func() ([]spec.AgentShown, error) { return f.Client.AgentsShown(ctx, project) }))
}

// FleetHeldNotes is the client's, as held.
func (f *fleetDatabase) FleetHeldNotes(ctx context.Context, project, machine string) ([]spec.HeldNote, error) {
	return cloned(f.notes(ctx, project, machine))
}

func (f *fleetDatabase) notes(ctx context.Context, project, machine string) ([]spec.HeldNote, error) {
	return f.kept.notes.read(project+"\x00"+machine, func() ([]spec.HeldNote, error) { return f.Client.FleetHeldNotes(ctx, project, machine) })
}

// HeldNotes is the client's, from the fleet's held notes, which are in the
// same order.
func (f *fleetDatabase) HeldNotes(ctx context.Context, project, machine, agent string) ([]spec.HeldNote, error) {
	all, err := f.notes(ctx, project, machine)
	if err != nil {
		return nil, err
	}
	var out []spec.HeldNote
	for _, n := range all {
		if n.Agent == agent {
			out = append(out, n)
		}
	}
	return out, nil
}

// Launch is the client's, from every agent's last launch.
func (f *fleetDatabase) Launch(ctx context.Context, project, agent string) (spec.Launch, bool, error) {
	all, err := f.kept.launches.read(project, func() ([]spec.Launch, error) { return f.Launches(ctx, project) })
	if err != nil {
		return spec.Launch{}, false, err
	}
	l, ok := first(all, func(l spec.Launch) bool { return l.Agent == agent })
	return l, ok, nil
}

// StartedConfig is the client's, from the config every agent was last started
// with. One that is not kept is asked for alone, which says what is missing.
func (f *fleetDatabase) StartedConfig(ctx context.Context, project, agent string) (spec.ConfigRow, error) {
	all, err := f.kept.configs.read(project, func() ([]spec.ConfigRow, error) { return f.StartedConfigs(ctx, project) })
	if err != nil {
		return spec.ConfigRow{}, err
	}
	c, ok := first(all, func(c spec.ConfigRow) bool { return c.Agent == agent })
	if !ok {
		return spec.ConfigRow{}, spec.ErrNoConfig
	}
	if c.At.IsZero() {
		return f.Client.StartedConfig(ctx, project, agent)
	}
	return c, nil
}

// Holds is the client's, as held.
func (f *fleetDatabase) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	return cloned(f.kept.holds.read(project, func() ([]spec.StopHold, error) { return f.Client.Holds(ctx, project) }))
}

// cloned is rows for a caller to change.
func cloned[T any](rows []T, err error) ([]T, error) { return slices.Clone(rows), err }

// first is the first of rows that is is true of.
func first[T any](rows []T, is func(T) bool) (row T, ok bool) {
	if i := slices.IndexFunc(rows, is); i >= 0 {
		return rows[i], true
	}
	return row, false
}

// heldRows is one table's rows, by what was asked for them.
type heldRows[T any] struct {
	mu    sync.Mutex
	drops uint64 // how often a commit moved the table
	rows  map[string][]T
}

// read is key's rows as held, else what load reads, held from then on unless a
// commit moved the table while it read. They are every reader's, never
// changed.
func (h *heldRows[T]) read(key string, load func() ([]T, error)) ([]T, error) {
	h.mu.Lock()
	rows, ok := h.rows[key]
	drops := h.drops
	h.mu.Unlock()
	if ok {
		return rows, nil
	}
	rows, err := load()
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.drops == drops {
		if h.rows == nil {
			h.rows = map[string][]T{}
		}
		h.rows[key] = rows
	}
	return rows, nil
}

func (h *heldRows[T]) drop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drops++
	h.rows = nil
}
