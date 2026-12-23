package cmd

// skein-engine's word on each agent in status: its agent_state row, read
// from the Engine's socket for a fleet on the Engine's list, set beside
// the agent's state, which it never replaces (R5). Status never starts the
// Engine, and waits for it statusread.EngineDeadline at most.

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/reasons"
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
// not be read: the list, or the Engine's answer, said once, and r's lines
// on the notices to the operator not delivered and on a channel (channel).
// A fleet not on the list reads nothing and has nothing unread; r says it
// is not kept, and why.
func (sr statusRead) markEngine(ctx context.Context, f *formation.Formation, channel func(bool) string, r *StatusReport) []string {
	project := f.Project
	lines, lerr := nowline.Overdue(sr.dirs.State, project, fleetNow())
	if r.RunLog = nowline.OverdueSaid(lines); lerr != nil {
		r.Unread = append(r.Unread, "the run-log lines held: "+lerr.Error())
	}
	r.ForgeLimit = forgelimit.Line(sr.dirs.State, fleetNow())
	handed, err := statusread.OnList(ctx, Engine.List, sr.dirs.State, project)
	if err != nil {
		return []string{"the Engine's list of fleets, so its rows: " + err.Error()}
	}
	if !handed && Engine.List != nil {
		r.NotKept = sr.notKept(ctx, f, r.Agents)
	}
	got := statusread.ReadEngine(ctx, handed, statusread.AgentStatesOf(EngineReads, sr.dirs.State, project))
	r.Notices, r.Channel = statusread.Notices{State: sr.dirs.State, Reads: EngineReads}.Read(ctx, handed, project).Status(time.Local), channel(handed)
	held := statusread.ReadHeld(ctx, handed && got.Unread == "", EngineHostQueue, sr.dirs.State, project)
	for i := range r.Agents {
		held.Mark(r.Agents[i].Name, &r.Agents[i].State, &r.Agents[i].Why, &r.Agents[i].Note)
		if row := got.Of(r.Agents[i].Name); row != nil {
			r.Agents[i].Engine = &EngineAgent{State: row.State, Machine: row.Machine, Since: row.Since, Seen: row.Seen, Source: statusread.SourceEngine}
		}
	}
	return got.Said(held)
}

// notKept is status's line on a fleet the Engine does not own, "" while
// none of agents runs or is queued: with nothing up, there is nothing to
// keep.
func (sr statusRead) notKept(ctx context.Context, f *formation.Formation, agents []AgentStatus) string {
	if !slices.ContainsFunc(agents, func(a AgentStatus) bool {
		s := contract.State(a.State)
		return s.Running() || s == contract.Queued
	}) {
		return ""
	}
	refusal := ""
	if EngineDoor != nil {
		if got, err := EngineDoor(sr.dirs.State).Fleets(ctx); err == nil {
			refusal = got.Refused[f.Project]
		}
	}
	return reasons.NotKept(f.Project, filepath.Dir(f.Path()), refusal)
}
