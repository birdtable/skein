//go:build cgo

package store

import (
	"context"
	"io"
	"path/filepath"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A standing reader or writer tells that it was reached, and lets nothing
// through until it is let go.
type standing struct {
	io.Reader
	io.Writer
	reached func()
	let     chan struct{}
}

func (s standing) Read(p []byte) (int, error) {
	s.reached()
	<-s.let
	return s.Reader.Read(p)
}

func (s standing) Write(p []byte) (int, error) {
	s.reached()
	<-s.let
	return s.Writer.Write(p)
}

// A question that stands in the middle of its rows, and a backup that stands
// in the middle of its own, hold up neither a write nor a cleaning, which
// both end before it does. The test judges the order, and no time.
//
// What it costs when this fails: each guarded tool call of a fleet waits for
// as long as a person's question or a backup runs.
func TestAWriteEndsWhileAQuestionOrABackupStands(t *testing.T) {
	t.Parallel()
	for what, do := range map[string]func(ctx context.Context, w *Writer, s standing, dir string) error{
		"a question": func(ctx context.Context, w *Writer, s standing, _ string) error {
			s.Writer = io.Discard
			return w.LedgerLines(ctx, "", s)
		},
		"a backup": func(ctx context.Context, w *Writer, s standing, dir string) error {
			w.reading = func(r io.Reader) io.Reader {
				s.Reader = r
				return s
			}
			return w.Backup(ctx, filepath.Join(dir, "copy.duckdb"))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, dir := fleetWriter(t), isolate.TempDir(t)
			chain(t, w, "acme", fewLines+1) // more lines than are read before the first is written
			sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) SELECT 'e-' || i, ?, 'engine', 'skein' FROM range(?) t(i)`, old(), 2*sweepChunk)

			ctx, cancel := context.WithTimeout(t.Context(), 6*readHang) // a hang's verdict
			defer cancel()
			reached, let, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			s := standing{reached: sync.OnceFunc(func() { close(reached) }), let: let}
			go func() { ended <- do(ctx, w, s, dir) }()
			select {
			case <-reached:
			case err := <-ended:
				t.Fatalf("%s ended before it stood: %v", what, err)
			}
			if err := w.Claim(ctx, "hub", "state", "idle", "a", spec.Unknown); err != nil {
				t.Errorf("a write beside %s: %v", what, err)
			}
			if _, err := w.Sweep(ctx, cutoff()); err != nil {
				t.Errorf("a cleaning beside %s: %v", what, err)
			}
			if n := rowCount(t, w, "events", "true"); n != 0 {
				t.Errorf("the cleaning beside %s left %d old rows", what, n)
			}
			select {
			case err := <-ended:
				t.Errorf("%s ended before the write did: %v", what, err)
				close(let)
				return
			default:
			}
			close(let)
			if err := <-ended; err != nil {
				t.Errorf("%s with a write and a cleaning beside it: %v", what, err)
			}
		})
	}
}
