package loop

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type queueEvents []spec.SpoolEvent

func (q *queueEvents) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	*q = append(*q, e)
	return nil
}

// A held start and its admission are each a line, recorded through the
// build's spool under the fleet's state folder and given to the engine too.
//
// What it costs when this fails: the morning report and the database lose
// which starts waited.
func TestAHeldStartIsRecordedAndSent(t *testing.T) { //nolint:paralleltest // it wires the build's spool write, which is the process's
	var states []string
	t.Cleanup(spec.RegisterSpoolAppend(func(ctx context.Context, state string, events spec.EngineEvents, e spec.SpoolEvent) error {
		states = append(states, state)
		return events.PutEvent(ctx, e, nil)
	}))
	var sent queueEvents
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	queued := Queued(paths.Dirs{State: "/state"}, &sent, "acme", func() time.Time { return at })
	queued(t.Context(), "builder-2", "the cap", false)
	queued(t.Context(), "builder-2", "the cap", true)
	if len(sent) != 2 || sent[0].Kind != "queue.held" || sent[1].Kind != "queue.admitted" ||
		sent[0].Agent != "builder-2" || sent[0].Str("why") != "the cap" || !sent[1].TS.Equal(at) {
		t.Errorf("sent %+v, want the hold and the admission", sent)
	}
	if len(states) != 2 || states[0] != "/state" {
		t.Errorf("recorded under %q, want the fleet's state folder each time", states)
	}
}
