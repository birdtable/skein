package process

// A fleet's bindings and agents' rows, which decisions read again and again,
// and what a screen shows of its agents, which each screen asks for, held by
// the engine from their first read. A write of the Engine's own drops what it
// may move before its caller is answered (confirmed), so the next read is made
// after it, and skein-database's stream drops what any commit moved (heard.go).
// The memory is the open database's: a close drops it, and a restore too.

import (
	"context"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A memory is what the engine holds of one open fleet database. A nil one
// holds nothing and reads each time.
type memory struct {
	bindings held[spec.Binding]
	agents   held[spec.AgentState]
	shown    held[spec.AgentShown]
}

// moved drops what a commit moved.
func (m *memory) moved(moved []spec.Moved) {
	for _, mv := range moved {
		switch mv.Table {
		case spec.MovedBindings:
			m.bindings.drop()
		case spec.MovedAgentStates:
			m.agents.drop()
		case spec.MovedAgentShown:
			m.shown.drop()
		}
	}
}

// confirmed drops what the write named write may have moved: an event's moves
// an agent's row and no binding, and every other may move any of them.
func (m *memory) confirmed(write string) {
	switch write {
	case "PutEvent", "PutEventLater":
		m.agents.drop()
	default:
		m.dropAll()
	}
}

func (m *memory) dropAll() {
	m.bindings.drop()
	m.agents.drop()
	m.shown.drop()
}

// Bindings is from's Bindings of project.
func (m *memory) Bindings(ctx context.Context, from spec.BindingLister, project string) ([]spec.Binding, error) {
	if m == nil {
		return from.Bindings(ctx, project)
	}
	return m.bindings.read(project, func() ([]spec.Binding, error) { return from.Bindings(ctx, project) })
}

// Binding is from's Binding of project's agent. Where the fleet's bindings
// can't be listed, from is asked for the one.
func (m *memory) Binding(ctx context.Context, from spec.BindingRows, project, agent string) (spec.Binding, error) {
	l, lists := from.(spec.BindingLister)
	if m == nil || !lists {
		return from.Binding(ctx, project, agent)
	}
	all, err := m.Bindings(ctx, l, project)
	if err != nil {
		return from.Binding(ctx, project, agent)
	}
	for _, b := range all {
		if b.Agent != agent {
			continue
		}
		if b.PID != nil {
			b.PID = new(*b.PID)
		}
		return b, nil
	}
	return spec.Binding{}, spec.ErrNoBinding
}

// An agentLister reads a fleet's agents' rows.
type agentLister interface {
	AgentStates(ctx context.Context, project string) ([]spec.AgentState, error)
}

// AgentStates is from's AgentStates of project.
func (m *memory) AgentStates(ctx context.Context, from agentLister, project string) ([]spec.AgentState, error) {
	if m == nil {
		return from.AgentStates(ctx, project)
	}
	return m.agents.read(project, func() ([]spec.AgentState, error) { return from.AgentStates(ctx, project) })
}

// ShownOf is door.Keeper's: rows' AgentsShown of project, held from its first
// read. What its values point to is held too, so it is read and never changed.
func (f *Fleets) ShownOf(ctx context.Context, rows door.Rows, project string) ([]spec.AgentShown, error) {
	m := f.memory(project)
	if m == nil {
		return rows.AgentsShown(ctx, project)
	}
	return m.shown.read(project, func() ([]spec.AgentShown, error) { return rows.AgentsShown(ctx, project) })
}

// held is one table's rows, by project.
type held[T any] struct {
	mu    sync.Mutex
	drops uint64 // how often a commit moved the table
	rows  map[string][]T
}

// read is project's rows as held, else what load reads, held from then on
// unless a commit moved the table while it read. The caller's to change.
func (h *held[T]) read(project string, load func() ([]T, error)) ([]T, error) {
	h.mu.Lock()
	rows, ok := h.rows[project]
	drops := h.drops
	h.mu.Unlock()
	if ok {
		return slices.Clone(rows), nil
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
		h.rows[project] = slices.Clone(rows)
	}
	return rows, nil
}

func (h *held[T]) drop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drops++
	h.rows = nil
}

// memory is what is held of the fleet name's open database, nil for none.
func (f *Fleets) memory(name string) *memory {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.memories[name]
}
