package cmd

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/bareclone"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// markKept marks the report taken from the Engine's reading as a live read
// marks its own (readStatus's and ReadStatus's marks, in their order),
// the agents' Engine rows among them: the reading holds the worker's build,
// not each agent's row as the Engine holds it now.
func markKept(ctx context.Context, d paths.Dirs, f *formation.Formation, r *StatusReport) {
	sr := statusRead{dirs: d}
	r.Unread = append(r.Unread, r.withHooks(sr.markEngine(ctx, f.Project, sr.channel(len(f.Agents)+len(f.Kinds), f.Notify.TellsNoPerson()), r))...)
	r.Sync = slices.Concat(fetchFailuresOf(cloneDirs(d, f)), bareclone.Lines(ctx, GitWrite, cloneDirs(d, f)))
	r.Tiers = f.NoTiers()
	var lag string
	if r.Roster, lag = rosterBehind(ctx, d, f, f.Path(), false); lag != "" {
		r.Unread = append(r.Unread, rosterUnread(lag))
	}
	if err := markAsleep(f, r); err != nil { //nolint:contextcheck // reads the stop files, as readStatus's same call does
		r.Unread = append(r.Unread, "the stops that hold agents down: "+err.Error())
	}
	if found, _, _, err := machineHomesIn(ctx, d); err == nil {
		for i := range r.Agents {
			r.Agents[i].Account, r.Agents[i].Note, r.Agents[i].limitUntil = accountOf(found, r.Agents[i].Home, r.Agents[i].Note, fleetNow())
		}
	}
	markTalking(f, r, fleetNow())
	markDrift(ctx, f, r)
	observe.MarkQueued(d, f.Project, r.Agents, func(a *AgentStatus) (string, *string, *string, *string) { return a.Name, &a.State, &a.Why, &a.Note })
	markAsked(f, r)
	r.Unread = append(r.Unread, observe.MarkDenied(d, f.Project, fleetNow(), r.Agents, func(a *AgentStatus) (string, *[]observe.Denial) { return a.Name, &a.Denied })...)
	r.Unarmed = lifecycle.PointsOffWired(ctx, f.ClonesIn(d))
}
