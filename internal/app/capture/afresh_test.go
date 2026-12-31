package capture

import (
	"context"
	"sync"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// restorable is a record that can be put back to an older one.
type restorable struct {
	mu sync.Mutex
	*factfake.FactRows
}

func (r *restorable) now() *factfake.FactRows {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.FactRows
}

func (r *restorable) restore(older *factfake.FactRows) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.FactRows = older
}

func (r *restorable) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	return r.now().FactsHeld(ctx, project, id, read)
}

func (r *restorable) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	return r.now().PutFacts(ctx, project, notes, sweeps)
}

// A restore takes the record back under a feed that read every transcript to
// its end. Once told, the feed puts back what the record no longer holds, of
// files that gained nothing since: one the backup held a part of, and one it
// held nothing of. What the record still holds is not counted again.
//
// What it costs when this fails: a session that had finished stays out of the
// record after a restore, and the spend an item's budget reads is short.
func TestAfterARestoreAnUnchangedTranscriptGetsItsRowsBack(t *testing.T) {
	t.Parallel()
	dir, backup := isolate.TempDir(t), &factfake.FactRows{}
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	part := session(t, dir, "s1", 40_000)
	round(t, worker(t, backup, time.Nanosecond), agents) // yesterday, as the backup holds it

	rows := &restorable{FactRows: &factfake.FactRows{}}
	appendReplies(t, part, "s1", 1, 50_000)
	whole := session(t, dir, "s2", 7_000)
	f := worker(t, rows, time.Nanosecond)
	round(t, f, agents)
	round(t, f, agents)

	rows.restore(backup)
	f.Afresh()
	round(t, f, agents)
	for p, want := range map[string]int64{part: 90_010, whole: 7_005} {
		if _, tokens, ok := held(t, rows, p); !ok || tokens != want {
			t.Errorf("%s: the restored record holds %d tokens (held %v), want %d", p, tokens, ok, want)
		}
	}
}
