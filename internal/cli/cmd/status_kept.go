package cmd

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// readStatusKept is status's report from the Engine's reading of the fleet
// where it is whole and young (statusread.KeptOf), with the line status says
// first, its age or why it read live: the
// report the worker built is the heavy part, and what status marks besides
// (readStatus's and ReadStatus's marks after their read, in their order) is
// marked here as on a live read: a mark added there is added here. Otherwise, and where the reading does not
// decode, the report is ReadStatus's, read live.
func readStatusKept(ctx context.Context, d paths.Dirs, file string) (StatusReport, []string, int) {
	f, code := load(d, file) //nolint:contextcheck // reads the roster file, as ReadStatus's same call does
	if f == nil {
		return StatusReport{}, nil, code
	}
	k, r := keptReading(ctx, d, f.Project), StatusReport{}
	if err := json.Unmarshal(k.Reading.Report, &r); !k.Live && err != nil {
		k = statusread.Kept{Live: true, Line: "the Engine's reading did not decode: " + err.Error() + ": read live"}
	}
	line := slices.DeleteFunc([]string{k.Line}, func(s string) bool { return s == "" })
	if k.Live {
		r, code := ReadStatus(ctx, d, file)
		return r, line, code
	}
	r.Sync = fetchFailuresOf(cloneDirs(d, f))
	var lag string
	if r.Roster, lag = rosterBehind(ctx, f.Path(), false); lag != "" {
		r.Unread = append(r.Unread, rosterUnread(lag))
	}
	if err := markAsleep(f, &r); err != nil { //nolint:contextcheck // reads the stop files, as readStatus's same call does
		r.Unread = append(r.Unread, "the stops that hold agents down: "+err.Error())
	}
	if found, _, _, err := machineHomes(d); err == nil {
		for i := range r.Agents {
			r.Agents[i].Account, r.Agents[i].Note, r.Agents[i].limitUntil = accountOf(found, r.Agents[i].Home, r.Agents[i].Note, fleetNow())
		}
	}
	markTalking(f, &r, fleetNow())
	markDrift(ctx, f, &r)
	observe.MarkQueued(d, f.Project, r.Agents, func(a *AgentStatus) (string, *string, *string, *string) { return a.Name, &a.State, &a.Why, &a.Note })
	markAsked(f, &r)
	r.Unread = append(r.Unread, observe.MarkDenied(d, f.Project, fleetNow(), r.Agents, func(a *AgentStatus) (string, *[]observe.Denial) { return a.Name, &a.Denied })...)
	r.Unarmed = pointsOff(ctx, f.ClonesIn(d))
	r.Worker, r.Unread = statusread.WorkerOf(d, f.Project, r.Unread)
	r.Reading = &statusread.ReadingAge{At: k.Reading.At, Rebuilding: k.Reading.Rebuilding, Failed: k.Reading.Failed}
	return r, line, 0
}

// keptReading is the Engine's reading of project, as statusread.KeptOf takes
// it; with no Engine wired, read live.
func keptReading(ctx context.Context, d paths.Dirs, project string) statusread.Kept {
	if EngineReadings == nil {
		return statusread.Kept{Live: true}
	}
	rr, ok := EngineReadings(d.State).(statusread.FleetReadings)
	if !ok {
		return statusread.Kept{Live: true}
	}
	return statusread.KeptOf(ctx, rr, project, fleetNow())
}
