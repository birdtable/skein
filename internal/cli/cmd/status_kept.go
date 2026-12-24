package cmd

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

// readStatusKept is status's report from the Engine's reading of the fleet
// where it is whole and young (statusread.KeptOf), with the line status says
// first, its age or why it read live: the
// report the worker built is the heavy part, and what status marks besides
// (readStatus's and ReadStatus's marks after their read, in their order) is
// marked here as on a live read: a mark added there is added here. Otherwise, and where the reading does not
// decode, the report is ReadStatus's, read live; where that has not ended
// within liveWithin and the reading is not too old, the reading answers after
// all, its age said. Where a reading answers, the report is there within
// answerWithin, however full the processor: what was not read by then is said
// unread.
func readStatusKept(ctx context.Context, d paths.Dirs, file string) (StatusReport, []string, int) {
	inTime, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	f, code := load(d, file) //nolint:contextcheck // reads the roster file, as ReadStatus's same call does
	if f == nil {
		return StatusReport{}, nil, code
	}
	k, r := keptReading(ctx, d, f.Project), StatusReport{}
	loop.SeedIndex(d, f.Project, k.World) // stale or young: the ledger is read past the worker's index either way
	if err := json.Unmarshal(k.Reading.Report, &r); (!k.Live || k.Older) && err != nil {
		k = statusread.Kept{Live: true, Line: "the Engine's reading did not decode: " + err.Error() + ": read live"}
	}
	if k.Live {
		read := ctx
		if k.Older {
			read = inTime
		}
		live, code, ended := readLive(read, d, file, k.Older)
		if ended {
			return live, slices.DeleteFunc([]string{k.Line}, func(s string) bool { return s == "" }), code
		}
		k.Line = k.OlderLine(fleetNow(), liveWithin)
	}
	r.dirs = d // no part of the document the reading holds, and what each mark reads under
	defer inbox.ReadOnce(d, f.Project)()
	markKept(inTime, d, f, &r)
	r.Worker, r.Unread = statusread.WorkerOf(d, f.Project, r.Unread)
	markWorkerCost(inTime, d.State, f.Project, &r)
	if inTime.Err() != nil {
		r.Unread = append(r.Unread, "what changed since the reading: not all of it was read within "+answerWithin.String())
	}
	statusStep("git", func() { markKeptGit(inTime, d, f, &r) }) // the slowest, so it has what time is left
	r.Reading = &statusread.ReadingAge{At: k.Reading.At, Rebuilding: k.Reading.Rebuilding, Failed: k.Reading.Failed}
	return r, []string{k.Line}, 0
}

// answerWithin is the longest status takes over a report where a reading of
// the Engine's can answer, its live read, its marks and its git checks
// together: 3 s for the command, less what it prints and runtimeWithin.
const answerWithin = 2500 * time.Millisecond

//nolint:gochecknoglobals // a test's bound and its live read
var (
	// liveWithin is how long of that status waits on its own read of the fleet
	// while an older reading of the Engine's can answer.
	liveWithin = 1500 * time.Millisecond
	liveStatus = ReadStatus
)

// readLive is liveStatus's report and exit code, and whether it ended: where
// older, it is cut off after liveWithin and left to end by itself, for a read
// that hangs may not heed its context.
func readLive(ctx context.Context, d paths.Dirs, file string, older bool) (r StatusReport, code int, ended bool) {
	if !older {
		r, code = liveStatus(ctx, d, file)
		return r, code, true
	}
	type answer struct {
		r    StatusReport
		code int
	}
	ctx, cancel := context.WithTimeout(ctx, liveWithin)
	defer cancel()
	got, read := make(chan answer, 1), liveStatus
	step.Go(ctx, func() {
		r, code := read(ctx, d, file)
		got <- answer{r, code}
	})
	select {
	case a := <-got:
		return a.r, a.code, ctx.Err() == nil // what the cut left unread is not the fleet's
	case <-ctx.Done():
		return StatusReport{}, 0, false
	}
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
