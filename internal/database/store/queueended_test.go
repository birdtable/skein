//go:build cgo

package store

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// endedMidJob is call, its context ended once the writer holds its job and
// before the job runs. The test is the writer, on a Writer whose own
// goroutine never starts, and it keeps the job's answer, so a call that
// stops waiting can only return for its context. Nothing orders what the
// call then reads against the job's write, so the race detector sees the
// two however they fall. A job run alone is waited for, so it is answered
// once it has run.
func endedMidJob(t *testing.T, s *Store, call func(ctx context.Context, w *Writer)) {
	t.Helper()
	w := newWriter(context.Background(), s)
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		var j job
		l := w.requests
		select {
		case j = <-w.in:
		case j = <-w.low:
			l = w.below
		}
		answer := j.err
		j.err = make(chan error, 1)
		cancel()
		w.commitBatch(l, []job{j})
		if err := <-j.err; j.do != nil {
			answer <- err
		}
	}()
	call(ctx, w)
	<-ran
}

// A write given up on once it is queued returns nothing the writer still
// writes: its result is read only once the queue answered nil.
//
// What it costs when this fails: the engine stopping during a write is a
// data race, and the race detector fails whichever test stopped one.
func TestAWriteEndedMidJobReturnsNothingTheWriterStillWrites(t *testing.T) {
	t.Parallel()
	fleet := func(t *testing.T) *Store {
		t.Helper()
		s, err := OpenFleetOn(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme", spec.FleetShare())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	machine := func(t *testing.T) *Store {
		t.Helper()
		m, err := OpenMachineOn(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, spec.MachineShare())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Close() })
		return &Store{db: m.db, hot: m.hot}
	}
	first := func(t *testing.T) []byte {
		t.Helper()
		return sealed(t, "acme", 1, "start", chainedOnto(spec.Head{}))
	}

	t.Run("Append", func(t *testing.T) {
		t.Parallel()
		line := first(t)
		endedMidJob(t, fleet(t), func(ctx context.Context, w *Writer) { _, _ = w.Append(ctx, line) })
	})
	t.Run("Tombstone", func(t *testing.T) {
		t.Parallel()
		s := fleet(t)
		piece := []byte("a piece to erase")
		if _, err := s.db.ExecContext(t.Context(), `INSERT INTO content (digest, bytes) VALUES (?, ?)`, digestOf(piece), piece); err != nil {
			t.Fatal(err)
		}
		line := erasure(t, 1, chainedOnto(spec.Head{}), piece, nil)
		endedMidJob(t, s, func(ctx context.Context, w *Writer) { _, _ = w.Tombstone(ctx, line) })
	})
	t.Run("ForgetProject", func(t *testing.T) {
		t.Parallel()
		endedMidJob(t, machine(t), func(ctx context.Context, w *Writer) { _, _ = w.ForgetProject(ctx, "acme") })
	})
	t.Run("Hand", func(t *testing.T) {
		t.Parallel()
		f := spec.Fleet{Name: "acme", File: isolate.TempDir(t)}
		endedMidJob(t, machine(t), func(ctx context.Context, w *Writer) { _, _ = w.FleetList().Hand(ctx, f) })
	})
	t.Run("Take", func(t *testing.T) {
		t.Parallel()
		endedMidJob(t, machine(t), func(ctx context.Context, w *Writer) { _, _ = w.FleetList().Take(ctx, "acme") })
	})
	t.Run("CountSend", func(t *testing.T) {
		t.Parallel()
		c := spec.SendCount{Project: "acme", Agent: "builder-2", To: "hub", At: time.Now(), Window: time.Minute, Limit: 6}
		endedMidJob(t, machine(t), func(ctx context.Context, w *Writer) { _, _ = w.CountSend(ctx, c) })
	})
	t.Run("sweepCheckpoints", func(t *testing.T) {
		t.Parallel()
		endedMidJob(t, fleet(t), func(ctx context.Context, w *Writer) { _, _ = w.sweepCheckpoints(ctx, time.Now()) })
	})
	// a compaction's two jobs hold what cleanUp then lets go, so each is
	// waited for
	compacting := func(t *testing.T, s *Store) *compaction {
		t.Helper()
		name, path, err := whereIs(t.Context(), s.db)
		if err != nil {
			t.Fatal(err)
		}
		return &compaction{name: name, path: path, part: path + compactSuffix, rule: compactRule(), rec: &recorder{max: 1}}
	}
	t.Run("compaction begin", func(t *testing.T) {
		t.Parallel()
		s := fleet(t)
		c := compacting(t, s)
		endedMidJob(t, s, func(ctx context.Context, w *Writer) {
			c.w = w
			_ = c.begin(ctx)
			_ = c.cleanUp()
		})
	})
	t.Run("compaction finish", func(t *testing.T) {
		t.Parallel()
		s := fleet(t)
		c := compacting(t, s)
		c.w = newWriter(context.Background(), s)
		go c.w.run()
		err := c.begin(t.Context())
		if err == nil {
			err = c.copyOut(t.Context())
		}
		close(c.w.in)
		close(c.w.low)
		<-c.w.done
		if err != nil {
			t.Fatal(err)
		}
		endedMidJob(t, s, func(ctx context.Context, w *Writer) {
			c.w = w
			_, _ = c.finish(ctx)
		})
		// after the writer is done: cleanUp's swap of the recorder would
		// order the read before the job's write, and hide a race
		if err := c.cleanUp(); err != nil {
			t.Error(err)
		}
	})
}
