package main

// What the Engine asks a fleet's database again and again, and few commits
// move: its bindings, its agents' rows and what a screen shows of them, its
// held notes, launches, started configs, holds, open notices, queue and held
// starts. Each list is held here from its first read, and an ask about one
// agent is answered from the fleet's list, so what a round asks does not grow
// with its agents. The Engine is the database's only writer: a write of its
// own drops what it may have moved before its caller is answered (tried),
// skein-database's stream drops what any commit moved (Moved), and a restore,
// a close and an open drop all of it (database.dropHeld). A read that failed
// is never held. The ledger's end, which a write of the Engine's own is added
// to and does not drop, is in keptledger.go, and what is asked with a time that
// moves each round in kepttimed.go.

import (
	"context"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// kept is what is held of one fleet's database.
type kept struct {
	bindings heldBindings
	agents   heldRows[spec.AgentState]
	shown    heldRows[spec.AgentShown]
	notes    heldRows[spec.HeldNote]
	launches heldRows[spec.Launch]
	configs  heldRows[spec.ConfigRow]
	holds    heldRows[spec.StopHold]
	notices  heldRows[spec.Notice]
	queue    heldRows[spec.Queued]
	starts   heldRows[spec.HostQueued]

	ledger heldLedger                 // the end of each machine's chain
	hooks  heldRows[hooksRead]        // each session's last hook event
	ends   heldRows[spec.EventCursor] // where the events of a kind end
	counts heldRows[int]              // the events up to a cursor
	kinds  heldRows[eventsRead]       // the events of one kind
}

// The lists whose writes skein-database's stream does not tell of: the
// Engine's own writes alone drop them.
const (
	noticesHeld = "notices"
	queueHeld   = "queue"
	startsHeld  = "host_queue"
)

// tables are the lists held, each by the table whose moves drop it.
func (k *kept) tables() heldTables {
	return heldTables{
		spec.MovedBindings: &k.bindings, spec.MovedAgentStates: &k.agents, spec.MovedAgentShown: &k.shown,
		spec.MovedInbox: &k.notes, spec.MovedLaunches: &k.launches, spec.MovedConfigs: &k.configs, spec.MovedHolds: &k.holds,
		noticesHeld: &k.notices, queueHeld: &k.queue, startsHeld: &k.starts,
		spec.MovedLedger: &k.ledger, spec.MovedEvents: several{&k.hooks, &k.ends, &k.counts, &k.kinds},
	}
}

// several are the lists one table's moves drop together.
type several []interface{ drop() }

func (s several) drop() {
	for _, h := range s {
		h.drop()
	}
}

// sealLine is the write of a ledger line, whose answer is the line as stored.
const sealLine = "SealLine"

// movedBy is the held tables each write may move. A write it does not name may
// move any of them.
//
//nolint:gochecknoglobals // a table, read only
var movedBy = map[string][]string{
	"DropHostTimer": {}, "PutFacts": {}, "PutHostTimer": {}, "PutTimer": {},
	putBinding: {spec.MovedBindings}, "MoveBinding": {spec.MovedBindings}, // each turn's start and end is a PutBinding
	"BindSession": {spec.MovedBindings, spec.MovedAgentStates, spec.MovedEvents},
	"EndSession":  {spec.MovedAgentStates}, "PutAgentRound": {spec.MovedAgentStates}, "PutAgentState": {spec.MovedAgentStates},
	"PutEvent": {spec.MovedAgentStates, spec.MovedEvents}, "PutEventLater": {spec.MovedAgentStates, spec.MovedEvents},
	sealLine:    {spec.MovedAgentStates, spec.MovedLedger},
	"SeeAgent":  {spec.MovedAgentStates},
	"DropShown": {spec.MovedAgentShown}, "ShowAgents": {spec.MovedAgentShown},
	"DropNotes": {spec.MovedInbox}, "HandNotes": {spec.MovedInbox}, "HoldNote": {spec.MovedInbox, spec.MovedLedger}, // one that answers an ask is a line too
	"PutLaunch":   {spec.MovedLaunches},
	"PutDecision": {spec.MovedLedger, spec.MovedEvents}, "DenyDecision": {spec.MovedLedger}, // a decision comes with its call's events
	"MoveConfigs": {spec.MovedConfigs}, "PutConfig": {spec.MovedConfigs},
	"PutHolds": {spec.MovedHolds}, "ReleaseHolds": {spec.MovedHolds},
	"AddNotice": {noticesHeld}, "PutNotice": {noticesHeld},
	"DoneQueued": {queueHeld}, "HoldQueued": {queueHeld}, "PutQueued": {queueHeld},
	"DropStart": {startsHeld}, "HoldStart": {startsHeld},
}

// heldTables are lists held of one database, each by its table.
type heldTables map[string]interface{ drop() }

// tried drops what a try of the write named write may have moved, as by says:
// all of it for a write by does not name. The list a adds its own row to stays;
// a is empty where the try got no answer.
func (h heldTables) tried(by map[string][]string, write string, a spec.DatabaseAnswer) {
	moved, known := by[write]
	if !known {
		h.dropAll()
		return
	}
	for _, t := range moved {
		if l, ok := h[t].(interface {
			answered(write string, a spec.DatabaseAnswer) bool
		}); ok && l.answered(write, a) {
			continue
		}
		h[t].drop()
	}
}

func (h heldTables) dropAll() {
	for _, t := range h {
		t.drop()
	}
}

// Moved drops what a commit moved; the ledger's end is told of the line.
func (f *fleetDatabase) Moved(moved []spec.Moved) {
	tables := f.kept.tables()
	for _, m := range moved {
		switch m.Table {
		case spec.MovedLedger:
			f.kept.ledger.moved(m)
			continue
		case spec.MovedBindings:
			f.kept.bindings.moved(m)
			continue
		}
		if h, ok := tables[m.Table]; ok {
			h.drop()
		}
	}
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

// OpenNotices is the client's, as held.
func (f *fleetDatabase) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	return cloned(f.kept.notices.read(project, func() ([]spec.Notice, error) { return f.Client.OpenNotices(ctx, project) }))
}

// Queued is the client's, as held.
func (f *fleetDatabase) Queued(ctx context.Context, project string) ([]spec.Queued, error) {
	return cloned(f.kept.queue.read(project, func() ([]spec.Queued, error) { return f.Client.Queued(ctx, project) }))
}

// HeldStarts is the client's, as held.
func (f *fleetDatabase) HeldStarts(ctx context.Context, project, machine string) ([]spec.HostQueued, error) {
	return cloned(f.kept.starts.read(project+"\x00"+machine, func() ([]spec.HostQueued, error) { return f.Client.HeldStarts(ctx, project, machine) }))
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

// heldKeys is how many asks' rows one list holds at most: past it, what is
// held goes, and each is read again as it is asked for.
const heldKeys = 64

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
	rows, ok, drops := h.held(key)
	if ok {
		return rows, nil
	}
	rows, err := load()
	if err != nil {
		return nil, err
	}
	h.hold(key, rows, drops)
	return rows, nil
}

// held is key's rows, whether any are held, and the drops so far, which hold
// is given with what is read next.
func (h *heldRows[T]) held(key string) (rows []T, ok bool, drops uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, ok = h.rows[key]
	return rows, ok, h.drops
}

// hold holds rows as key's, read when drops was the count, unless a commit
// moved the table since.
func (h *heldRows[T]) hold(key string, rows []T, drops uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.drops != drops {
		return
	}
	if _, ok := h.rows[key]; h.rows == nil || (!ok && len(h.rows) >= heldKeys) {
		h.rows = map[string][]T{}
	}
	h.rows[key] = rows
}

func (h *heldRows[T]) drop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropLocked()
}

func (h *heldRows[T]) dropLocked() {
	h.drops++
	h.rows = nil
}
