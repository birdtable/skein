package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineSums is the read of the sums of the machine's events from
// skein-engine under a state folder, as the binary wires it; nil reads the
// spool alone.
var EngineSums func(state string) spec.MachineEventSums //nolint:gochecknoglobals // the binary's wiring, as anchoring.Door

// engineWait is the longest Called waits for skein-engine's sums: an Engine
// that is stuck leaves doctor reading the spool, said, never hung.
const engineWait = 2 * time.Second

// Called is every outside call the record under d holds from since to now,
// summed, and what of it could not be read: the machine scope's spool lines
// and, where EngineSums is wired, skein-engine's sums of the spans the lines
// do not reach. An Engine that does not answer is said unread, and the
// lines are read all the same. Where the machine has no database, the
// Engine never held a call here, and the lines are the whole record.
func Called(d paths.Dirs, since, now time.Time) ([]spec.EventSum, []string) {
	var sums spec.MachineEventSums
	if EngineSums != nil && engineHolds(d) {
		sums = EngineSums(d.State)
	}
	ctx, cancel := context.WithTimeout(context.Background(), engineWait) //nolint:forbidigo // go.concurrency.1: bounded by engineWait; doctor's read takes no context
	defer cancel()
	return CalledFrom(ctx, d, sums, since, now)
}

// engineHolds is whether the machine's database under d is there, so the
// Engine may hold calls the lines do not; a path that cannot be read is
// taken as there, and the Engine asked.
func engineHolds(d paths.Dirs) bool {
	p, err := d.MachineDatabase()
	if err != nil {
		return true
	}
	_, err = os.Stat(p)
	return !errors.Is(err, fs.ErrNotExist)
}

// CalledFrom is Called with sums, nil for the spool alone. The Engine holds
// every call the lines do, so it is asked only for the spans before the
// oldest line and after the newest, or the whole window where there is no
// line, and no call is counted twice.
func CalledFrom(ctx context.Context, d paths.Dirs, sums spec.MachineEventSums, since, now time.Time) ([]spec.EventSum, []string) {
	lines, unread := spool.Called(d, since, now)
	out := make([]spec.EventSum, 0, len(lines))
	for _, e := range lines {
		out = append(out, spec.EventSum{Kind: e.Kind(), Adapter: e.Adapter, Op: e.Op, Outcome: e.Outcome, Reason: e.Reason, Count: 1, Latest: e.Start})
	}
	if sums == nil {
		return out, unread
	}
	odd := 0
	for _, s := range uncovered(lines, since, now) {
		got, err := sums.MachineEventSums(ctx, spec.EdgeKindPrefix, s[0], s[1])
		if err != nil {
			return out, append(unread, "skein-engine's record of the outside calls: "+err.Error())
		}
		for _, g := range got {
			if g.Adapter == "" || !g.Outcome.Valid() {
				odd += g.Count
				continue
			}
			out = append(out, g)
		}
	}
	if odd > 0 {
		unread = append(unread, fmt.Sprintf("skein-engine's record: %d events are not an edge", odd))
	}
	return out, unread
}

// uncovered are the spans of since to now, inclusive, that lines, the
// calls the spool holds, do not reach: before the oldest and after the
// newest, or the whole window with none. The Engine keeps a time to the
// microsecond, so each span stops a microsecond short of the line it meets.
func uncovered(lines []spec.Edge, since, now time.Time) [][2]time.Time {
	if len(lines) == 0 {
		return [][2]time.Time{{since, now}}
	}
	oldest, newest := lines[0].Start, lines[0].Start
	for _, e := range lines[1:] {
		oldest, newest = minTime(oldest, e.Start), maxTime(newest, e.Start)
	}
	var out [][2]time.Time
	if to := oldest.Truncate(time.Microsecond).Add(-time.Microsecond); !to.Before(since) {
		out = append(out, [2]time.Time{since, to})
	}
	if from := newest.Truncate(time.Microsecond).Add(time.Microsecond); !from.After(now) {
		out = append(out, [2]time.Time{from, now})
	}
	return out
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
