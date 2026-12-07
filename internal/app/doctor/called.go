package doctor

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineRows is the read of the machine's events from skein-engine under a
// state folder, as the binary wires it; nil reads the spool alone.
var EngineRows func(state string) spec.MachineEventReads //nolint:gochecknoglobals // the binary's wiring, as anchoring.Door

// engineWait is the longest Called waits for skein-engine's rows: an Engine
// that is stuck leaves doctor reading the spool, said, never hung.
const engineWait = 2 * time.Second

// Called is every outside call the record under d holds from since to now:
// the machine scope's spool lines and, where EngineRows is wired,
// skein-engine's rows of the machine's edge events beside them, each event
// once, and what of it could not be read. An Engine that does not answer is
// said unread, and the lines are read all the same.
func Called(d paths.Dirs, since, now time.Time) ([]spec.Edge, []string) {
	var rows spec.MachineEventReads
	if EngineRows != nil {
		rows = EngineRows(d.State)
	}
	ctx, cancel := context.WithTimeout(context.Background(), engineWait) //nolint:forbidigo // go.concurrency.1: bounded by engineWait; doctor's read takes no context
	defer cancel()
	return called(ctx, d, rows, since, now)
}

// called is Called with rows, nil for the spool alone.
func called(ctx context.Context, d paths.Dirs, rows spec.MachineEventReads, since, now time.Time) ([]spec.Edge, []string) {
	var held []spec.SpoolEvent
	var unread []string
	if rows != nil {
		got, err := rows.MachineEventsOfKind(ctx, spec.EdgeKindPrefix, since, now)
		if err != nil {
			unread = append(unread, "skein-engine's record of the outside calls: "+err.Error())
		}
		held = got
	}
	out, more := spool.Called(d, since, now, held)
	return out, append(unread, more...)
}
