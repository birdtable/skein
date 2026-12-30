//go:build cgo

package store

import (
	"flag" //nolint:depguard // a test flag of go test, not a flag of the command
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// longRun is how long TestTheWriterHoldsOverALongRun goes on for. Without
// it the test makes three short sessions, so every run holds the same
// things in seconds; a long run is
// go test ./internal/database/store -run LongRun -timeout 0 -v -longrun 30m.
var longRun = flag.Duration("longrun", 0, "keep the store's long run going for this long") //nolint:gochecknoglobals // go test reads a flag before any test runs

// One database file takes session after session of a Writer, each with
// agents writing at once while a reader counts, and is closed and opened
// again between them. Every write answered nil is there after each reopen,
// each source's cursor is its last, and the count a reader sees never falls.
// The log says each session's time and the file's size, for a person to see
// either one climb.
//
// What it costs when this fails: a database that is fine on its first day
// loses rows, or stops opening, once an engine has run for long.
func TestTheWriterHoldsOverALongRun(t *testing.T) {
	t.Parallel()
	const agents = 8
	each := 10
	if *longRun > 0 {
		each = 250
	}
	path := filepath.Join(isolate.TempDir(t), "record.duckdb")
	soakEnds := time.Now().Add(*longRun)
	written := 0 // by each agent, over every session
	for session := 1; session <= 3 || time.Now().Before(soakEnds); session++ {
		began := time.Now()
		w, err := OpenWriter(t.Context(), path)
		if err != nil {
			t.Fatalf("session %d: the database did not open: %v", session, err)
		}
		writeAndRead(t, w, session, agents, written, each)
		written += each
		if err := w.Close(); err != nil {
			t.Fatalf("session %d: close: %v", session, err)
		}
		stillThere(t, path, session, agents, written)
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("session %d: %d facts, %s for this session, file %d bytes", session, agents*written, time.Since(began).Round(time.Millisecond), fi.Size())
	}
}

// writeAndRead is one session: each of agents makes each writes, the first
// numbered from, while one reader counts the facts until they are done.
func writeAndRead(t *testing.T, w *Writer, session, agents, from, each int) {
	t.Helper()
	var writers, reader sync.WaitGroup
	done := make(chan struct{})
	reader.Go(func() {
		last := 0
		for {
			var n int
			if err := w.s.db.QueryRowContext(t.Context(), "SELECT count(*) FROM facts").Scan(&n); err != nil || n < last {
				t.Errorf("session %d: a read during writes counted %d after %d (%v)", session, n, last, err)
				return
			}
			last = n
			select {
			case <-done:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	})
	for a := range agents {
		writers.Go(func() {
			name := fmt.Sprintf("builder-%d", a)
			for i := from; i < from+each; i++ {
				f := spec.Fact{Entity: name, Field: "state", Value: "idle", Source: name, At: time.Date(2026, 12, 7, 9, 0, i, 0, time.UTC)}
				if err := w.Put(t.Context(), []spec.Fact{f}, name, fmt.Sprint(i)); err != nil {
					t.Errorf("session %d: %s's write %d: %v", session, name, i, err)
					return
				}
			}
		})
	}
	writers.Wait()
	close(done)
	reader.Wait()
	if t.Failed() {
		t.FailNow()
	}
}

// stillThere opens the database again and holds that each agent's written
// facts and its last cursor are in it.
func stillThere(t *testing.T, path string, session, agents, written int) {
	t.Helper()
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("session %d: the database did not open again: %v", session, err)
	}
	defer func() { _ = s.Close() }()
	for a := range agents {
		name := fmt.Sprintf("builder-%d", a)
		var n int
		var cursor string
		err := s.db.QueryRowContext(t.Context(), "SELECT (SELECT count(*) FROM facts WHERE source = ?), (SELECT cursor FROM cursors WHERE source = ?)", name, name).Scan(&n, &cursor)
		if err != nil || n != written || cursor != fmt.Sprint(written-1) {
			t.Fatalf("session %d: %s has %d facts and cursor %q (%v), want %d and %d", session, name, n, cursor, err, written, written-1)
		}
	}
}
