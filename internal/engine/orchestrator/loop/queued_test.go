package loop

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type queueEvents []spec.SpoolEvent

func (q *queueEvents) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	*q = append(*q, e)
	return nil
}

// A held start and its admission are each a line, given to the engine too.
//
// What it costs when this fails: the morning report and the database lose
// which starts waited.
func TestAHeldStartIsRecordedAndSent(t *testing.T) {
	t.Parallel()
	var sent queueEvents
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	queued := Queued(paths.Dirs{State: isolate.TempDir(t)}, &sent, "acme", func() time.Time { return at })
	queued("builder-2", "the cap", false)
	queued("builder-2", "the cap", true)
	if len(sent) != 2 || sent[0].Kind != "queue.held" || sent[1].Kind != "queue.admitted" ||
		sent[0].Agent != "builder-2" || sent[0].Str("why") != "the cap" || !sent[1].TS.Equal(at) {
		t.Errorf("sent %+v, want the hold and the admission", sent)
	}
}
