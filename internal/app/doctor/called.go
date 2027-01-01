package doctor

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineSums is the read of the sums of the machine's events from
// skein-engine under a state folder, as the binary wires it; nil reads
// nothing, said.
var EngineSums func(state string) spec.MachineEventSums //nolint:gochecknoglobals // the binary's wiring, as anchoring.Door

// engineWait is the longest Called waits for skein-engine's sums: an Engine
// that is stuck leaves doctor saying so, never hung.
const engineWait = 2 * time.Second

// Called is every outside call the record under d holds from since to now,
// summed, and what of it could not be read: skein-engine's sums of the
// machine's rows. An Engine that does not answer, or no read wired, is said
// unread.
func Called(d paths.Dirs, since, now time.Time) ([]spec.EventSum, []string) {
	var sums spec.MachineEventSums
	if EngineSums != nil {
		sums = EngineSums(d.State)
	}
	ctx, cancel := context.WithTimeout(context.Background(), engineWait) //nolint:forbidigo // go.concurrency.1: bounded by engineWait; doctor's read takes no context
	defer cancel()
	return CalledFrom(ctx, sums, since, now)
}

// CalledFrom is Called with sums, skein-engine's read: its sums of the
// outside calls from since to now, a sum that is not an edge said unread.
// A nil sums reads nothing and says so.
func CalledFrom(ctx context.Context, sums spec.MachineEventSums, since, now time.Time) ([]spec.EventSum, []string) {
	if sums == nil {
		return nil, []string{spec.EngineTitle + "'s record of the outside calls: no read of it is wired"}
	}
	got, err := sums.MachineEventSums(ctx, spec.EdgeKindPrefix, since, now)
	if err != nil {
		return nil, []string{spec.EngineTitle + "'s record of the outside calls: " + err.Error()}
	}
	out := make([]spec.EventSum, 0, len(got))
	odd := 0
	for _, g := range got {
		if g.Adapter == "" || !g.Outcome.Valid() {
			odd += g.Count
			continue
		}
		out = append(out, g)
	}
	if odd > 0 {
		return out, []string{fmt.Sprintf("%s's record: %d events are not an edge", spec.EngineTitle, odd)}
	}
	return out, nil
}
