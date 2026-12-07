package cmd

// skein-engine's word on each agent in status: its agent_state row, read
// from the Engine's socket for a fleet on the Engine's list, set beside
// the agent's state, which it never replaces (R5). Status never starts the
// Engine, and waits for it statusread.EngineDeadline at most.

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineReads is the reader of the rows skein-engine holds, the Engine
// whose state folder it is given; cmd/skein wires engineclient's.
var EngineReads func(state string) spec.EngineReads //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// EngineAgent is an agent's agent_state row as skein-engine holds it:
// running, parked or stopped, on Machine, since Since, last seen alive
// at Seen. Source is always "engine".
type EngineAgent struct {
	State   string    `json:"state"`
	Machine string    `json:"machine"`
	Since   time.Time `json:"since"`
	Seen    time.Time `json:"seen"`
	Source  string    `json:"source"`
}

// markEngine sets each agent's Engine row from what skein-engine holds of
// the fleet project, where it is on the Engine's list, and is what could
// not be read: the list, or the Engine's answer, said once. A fleet not
// on the list reads nothing and has nothing unread.
func (sr statusRead) markEngine(ctx context.Context, project string, r *StatusReport) []string {
	handed, err := onEngineList(sr.dirs.State, project)
	if err != nil {
		return []string{"the Engine's list of fleets, so its rows: " + err.Error()}
	}
	var read func(context.Context) ([]spec.AgentState, error)
	if EngineReads != nil {
		reads := EngineReads(sr.dirs.State)
		read = func(ctx context.Context) ([]spec.AgentState, error) { return reads.AgentStates(ctx, project) }
	}
	got := statusread.ReadEngine(ctx, handed, read)
	held := statusread.ReadHeld(ctx, handed && got.Unread == "", EngineHostQueue, sr.dirs.State, project)
	for i := range r.Agents {
		held.Mark(r.Agents[i].Name, &r.Agents[i].State, &r.Agents[i].Why, &r.Agents[i].Note)
		if row := got.Of(r.Agents[i].Name); row != nil {
			r.Agents[i].Engine = &EngineAgent{State: row.State, Machine: row.Machine, Since: row.Since, Seen: row.Seen, Source: statusread.SourceEngine}
		}
	}
	return got.Said(held)
}

// onEngineList is whether the fleet project is on the Engine's list in
// skein's state folder state.
func onEngineList(state, project string) (bool, error) {
	if Engine.List == nil {
		return false, nil
	}
	listed, err := Engine.List(state).Read()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(listed, func(f spec.Fleet) bool { return f.Name == project }), nil
}
