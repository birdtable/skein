//go:build cgo

package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The writer is a Store: the contract every Store keeps holds through it.
//
// What it costs when this fails: whatever is handed the writer as its
// Store gets other answers than the Store port promises.
func TestTheWriterKeepsTheContract(t *testing.T) {
	t.Parallel()
	fresh := func() spec.Store {
		w, err := OpenWriter(t.Context(), "")
		if err != nil {
			panic(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	spec.Suite(t, fresh)
	spec.NotYet(t, fresh, "Append", "Subscribe", "Replicate", "Tombstone")
}

// held is a writer whose goroutine waits until n writes are queued, so they
// are one transaction's; each write's error comes back on its own channel,
// in the order of calls.
func held(t *testing.T, s *Store, calls []func(*Writer) error) (*Writer, []error) {
	t.Helper()
	w := newWriter(t.Context(), s)
	t.Cleanup(func() { _ = w.Close() })
	errs := make([]error, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Go(func() { errs[i] = call(w) })
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(w.in) < len(calls) {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d writes were queued in 10 s", len(w.in), len(calls))
		}
		runtime.Gosched()
	}
	go w.run()
	wg.Wait()
	return w, errs
}

// fact is the i-th made-up fact of entity.
func fact(entity string, i int) spec.Fact {
	return spec.Fact{Entity: entity, Field: "state", Value: "idle", Source: "hook", At: time.Date(2026, 12, 7, 9, 0, i, 0, time.UTC)}
}

// rows is how many rows view holds.
func rows(t *testing.T, s spec.Store, view string, filter map[string]string) int {
	t.Helper()
	r, err := s.Query(t.Context(), view, filter, spec.Page{})
	if err != nil {
		t.Fatal(err)
	}
	return len(r.Rows)
}

// Writes queued while a transaction commits share the next one: twenty
// writes waiting at once are one commit, and each lands.
//
// What it costs when this fails: every write is its own commit, and agents
// writing at once wait on each other's disk syncs.
func TestWritesWaitingAtOnceShareOneCommit(t *testing.T) {
	t.Parallel()
	s := open(t, "")
	calls := make([]func(*Writer) error, 20)
	for i := range calls {
		calls[i] = func(w *Writer) error {
			return w.Put(t.Context(), []spec.Fact{fact("builder-2", i)}, "hook", fmt.Sprint(i))
		}
	}
	w, errs := held(t, s, calls)
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if n := w.commits.Load(); n != 1 {
		t.Errorf("20 waiting writes took %d commits, want 1", n)
	}
	if n := rows(t, w, spec.ViewFacts, nil); n != 20 {
		t.Errorf("%d facts landed, want 20", n)
	}
}

// A write that fails in a shared transaction fails alone: the others in it
// land, and nothing of the failed one is kept.
//
// What it costs when this fails: one agent's bad write loses every other
// agent's writes that shared its commit.
func TestAWriteThatFailsFailsAlone(t *testing.T) {
	t.Parallel()
	s := open(t, "")
	w, errs := held(t, s, []func(*Writer) error{
		func(w *Writer) error { return w.Put(t.Context(), []spec.Fact{fact("hub", 1)}, "hook", "1") },
		func(w *Writer) error {
			return w.Put(t.Context(), []spec.Fact{fact("builder-2", 1), {Entity: "builder-2"}}, "roster", "9")
		},
		func(w *Writer) error { return w.Claim(t.Context(), "hub", "lead", "hub", "roster", 2) },
	})
	if errs[0] != nil || errs[2] != nil || errs[1] == nil || !strings.Contains(errs[1].Error(), "no entity or no field") {
		t.Fatalf("errors %v: want the second write's alone", errs)
	}
	if facts, claims, mine := rows(t, w, spec.ViewFacts, nil), rows(t, w, spec.ViewClaims, nil), rows(t, w, spec.ViewFacts, map[string]string{"entity": "builder-2"}); facts != 1 || claims != 1 || mine != 0 {
		t.Errorf("%d facts, %d claims and %d of the failed write's facts landed, want 1, 1 and 0", facts, claims, mine)
	}
}

// Many writers at once all land, through one writer, in fewer commits than
// writes.
//
// What it costs when this fails: a write is lost or doubled when agents
// write at the same moment.
func TestWritersAtOnceAllLand(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	const agents, each = 50, 20
	errs := make(chan error, agents*each)
	var wg sync.WaitGroup
	for a := range agents {
		wg.Go(func() {
			for i := range each {
				errs <- w.Put(t.Context(), []spec.Fact{fact(fmt.Sprintf("builder-%d", a), i)}, fmt.Sprintf("hook-%d", a), fmt.Sprint(i))
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := rows(t, w, spec.ViewFacts, nil); n != agents*each {
		t.Errorf("%d facts landed, want %d", n, agents*each)
	}
	if n := w.commits.Load(); n > agents*each {
		t.Errorf("%d commits for %d writes", n, agents*each)
	}
}

// Close commits what is queued before it stops, and a write after it is
// refused: the database file holds every write that was answered nil.
//
// What it costs when this fails: the engine stops and drops writes it had
// already taken, or a late write is answered as if it had landed.
func TestCloseCommitsWhatIsQueuedAndRefusesAfter(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "record.duckdb")
	w, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := w.Claim(t.Context(), "hub", "lead", fmt.Sprint(i), "roster", 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Claim(t.Context(), "hub", "lead", "late", "roster", 2); !errors.Is(err, ErrClosed) {
		t.Errorf("a write after Close: %v, want ErrClosed", err)
	}
	if err := w.Close(); err != nil {
		t.Errorf("a second Close: %v", err)
	}
	if n := rows(t, open(t, path), spec.ViewClaims, nil); n != 3 {
		t.Errorf("the file holds %d claims after Close, want 3", n)
	}
}

// A write whose caller has already given up is not queued.
//
// What it costs when this fails: a command that timed out still writes,
// and says it did not.
func TestAWriteWhoseCallerGaveUpIsNotMade(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := w.Claim(ctx, "hub", "lead", "hub", "roster", 2); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled write: %v", err)
	}
	if n := rows(t, w, spec.ViewClaims, nil); n != 0 {
		t.Errorf("%d claims landed from a cancelled write", n)
	}
}
