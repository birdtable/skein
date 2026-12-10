package cmd

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// lastContext is the context agent's session had at its last reply, from
// the transcripts the view reads, asked only of an agent about to resume.
func (fl *crew) lastContext(agent string) (int64, bool) {
	q := spec.ContextsAsk{Project: fl.Roster.Project, At: time.Now(), Homes: statusread.HomeDirs(fl.Homes)}
	cands, _ := candidates(rootCtx(), fl.Dirs, fl.Roster)
	for _, c := range cands {
		if c.Agent == agent && c.Dir != "" {
			q.Agents = append(q.Agents, spec.ContextAsk{Agent: agent, Dir: c.Dir, Session: fl.World.Observed[agent].Session, Binding: c.Binding, Others: slices.Collect(maps.Keys(statusread.Others(fl.Sessions(), cands, agent)))})
		}
	}
	got, _ := statusread.Contexts(context.Background(), EngineReads, fl.Dirs.State, q) //nolint:forbidigo // the plan asks LastContext with no context; EngineDeadline bounds the read
	if used := got[agent].Context; used != nil {
		return int64(*used), true
	}
	return 0, false
}

func (r reading) Cleared(agent string) bool {
	return bound.Cleared(bound.WithCache(rootCtx(), r.at.bindings), r.fl.Dirs, r.fl.Roster.Project, agent)
}

func (r reading) LastContext(agent string) (int64, bool) { return r.fl.lastContext(agent) }

func (l logLines) Ending(agent string) (bool, bool) { return ledger.Ending(l.lines, agent) }
