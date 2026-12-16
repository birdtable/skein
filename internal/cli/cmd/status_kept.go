package cmd

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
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
	loop.SeedIndex(d, f.Project, k.World) // stale or young: the ledger is read past the worker's index either way
	if err := json.Unmarshal(k.Reading.Report, &r); !k.Live && err != nil {
		k = statusread.Kept{Live: true, Line: "the Engine's reading did not decode: " + err.Error() + ": read live"}
	}
	line := slices.DeleteFunc([]string{k.Line}, func(s string) bool { return s == "" })
	if k.Live {
		r, code := ReadStatus(ctx, d, file)
		return r, line, code
	}
	markKept(ctx, d, f, &r)
	r.Worker, r.Unread = statusread.WorkerOf(d, f.Project, r.Unread)
	markWorkerCost(ctx, d.State, f.Project, &r)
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
