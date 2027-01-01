//go:build cgo

package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

var errWontOpen = errors.New("the disk does not answer")

// A reopener is a fleet's writer whose file opens again after a swap as the
// test says, with what it told of its file.
type reopener struct {
	*Writer
	mu    sync.Mutex
	fails int // the tries left that fail
	tries int
	told  []error
	held  chan struct{} // where set, a try ends once it is closed
	began chan struct{}
}

func reopening(t *testing.T) *reopener {
	t.Helper()
	w, err := OpenWriter(t.Context(), filepath.Join(isolate.TempDir(t), "record.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	r := &reopener{Writer: w, began: make(chan struct{}, 1)}
	w.TellFile(func(err error) { r.mu.Lock(); r.told = append(r.told, err); r.mu.Unlock() })
	remake := w.s.hot.remake
	w.s.hot.remake = func() (driver.Connector, error) {
		r.mu.Lock()
		r.tries++
		fail, held := r.fails > 0, r.held
		if fail {
			r.fails--
		}
		r.mu.Unlock()
		if held != nil {
			r.began <- struct{}{}
			<-held
		}
		if fail {
			return nil, errWontOpen
		}
		return remake()
	}
	return r
}

// closes has a swap close the file and open it again, as a give-back does,
// put run between the two, and is how that went.
func (r *reopener) closes(ctx context.Context, put func() error) error {
	return r.alone(ctx, "close the file and open it again", func(context.Context) error {
		_, err := r.s.hot.swap(r.s.db, time.Now().Add(time.Second), put)
		return err
	})
}

func nothing() error { return nil }

func (r *reopener) claims(ctx context.Context, value string) error {
	return r.Claim(ctx, "thing", "field", value, "test", spec.Reported)
}

// has fails t where the claims are not want, each once.
func (r *reopener) has(t *testing.T, want ...string) {
	t.Helper()
	rows, err := r.s.db.QueryContext(t.Context(), `SELECT value FROM claims ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		got = append(got, v)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the rows are %q, want %q", got, want)
	}
}

// due has the next try's pause be over.
func (r *reopener) due() {
	r.s.hot.mu.Lock()
	defer r.s.hot.mu.Unlock()
	r.s.hot.again = time.Time{}
}

// A file that did not open again once is opened by the next request, which
// is answered, and no row is lost or there twice.
//
// What it costs when this fails: one bad moment of the disk after a give-back
// or a compaction, and a fleet's database answers nothing until a person
// restarts skein.
func TestAFileThatDidNotOpenAgainIsOpenedByTheNextRequest(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := reopening(t)
	if err := r.claims(ctx, "before"); err != nil {
		t.Fatal(err)
	}
	r.fails = 1
	if err := r.closes(ctx, nothing); !errors.Is(err, spec.ErrNotReopened) || !errors.Is(err, errWontOpen) {
		t.Fatalf("the swap: %v, want %v and its reason", err, spec.ErrNotReopened)
	}
	if err := r.claims(ctx, "after"); err != nil {
		t.Errorf("the request after it: %v", err)
	}
	r.has(t, "before", "after")
	if len(r.told) != 2 || !errors.Is(r.told[0], errWontOpen) || r.told[1] != nil {
		t.Errorf("told %v, want the reason and then that it is open", r.told)
	}
}

// A file that won't open is tried once a pause, however many ask, each told
// why, and the reason is told once; once it opens, a request is answered and
// what was there is there.
//
// What it costs when this fails: a broken file is opened in a loop, which
// takes a core and fills the log, or is never tried again.
func TestAFileThatWontOpenIsTriedOncePerPause(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := reopening(t)
	if err := r.claims(ctx, "before"); err != nil {
		t.Fatal(err)
	}
	r.fails = 1000
	r.s.hot.reopenEvery = time.Hour
	if err := r.closes(ctx, nothing); !errors.Is(err, spec.ErrNotReopened) {
		t.Fatalf("the swap: %v", err)
	}
	for pause := range 3 { // the swap's own try was the first
		var all sync.WaitGroup
		for range 30 {
			all.Go(func() {
				if err := r.s.db.PingContext(ctx); !errors.Is(err, spec.ErrNotReopened) || !errors.Is(err, errWontOpen) {
					t.Errorf("a request meanwhile: %v, want %v and its reason", err, spec.ErrNotReopened)
				}
			})
		}
		all.Wait()
		if want := pause + 2; r.tries != want {
			t.Errorf("after %d pauses it was tried %d times, want %d", pause, r.tries, want)
		}
		r.due()
	}
	if len(r.told) != 1 {
		t.Errorf("told %v, want the one reason once", r.told)
	}
	r.fails = 0
	if err := r.claims(ctx, "after"); err != nil {
		t.Errorf("a request once it opens: %v", err)
	}
	r.has(t, "before", "after")
	if len(r.told) != 2 || r.told[1] != nil {
		t.Errorf("told %v, want that it is open again too", r.told)
	}
}

// A file that is gone is not opened again: an empty one in its place would
// answer as if the fleet had no rows. Back in its place, it is opened.
//
// What it costs when this fails: a fleet's history reads as empty, and what
// is written goes to a new file.
func TestAFileThatIsGoneIsNotMadeAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := reopening(t)
	if err := r.claims(ctx, "before"); err != nil {
		t.Fatal(err)
	}
	path := r.s.hot.path
	if err := r.closes(ctx, func() error { return os.Rename(path, path+".away") }); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the swap: %v, want that the file is gone", err)
	}
	if err := r.claims(ctx, "meanwhile"); !errors.Is(err, spec.ErrNotReopened) {
		t.Errorf("a request meanwhile: %v, want %v", err, spec.ErrNotReopened)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file was made in its place: %v", err)
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	r.due()
	if err := r.claims(ctx, "after"); err != nil {
		t.Errorf("a request once it is back: %v", err)
	}
	r.has(t, "before", "after")
}

// A database closed while its file is being opened again is closed once that
// has ended, and holds the file no more.
//
// What it costs when this fails: a close leaves the file open, and a restore
// replaces it under DuckDB.
func TestACloseWaitsForTheFileOpenedAgain(t *testing.T) {
	t.Parallel()
	r := reopening(t)
	r.fails = 1
	if err := r.closes(t.Context(), nothing); !errors.Is(err, spec.ErrNotReopened) {
		t.Fatalf("the swap: %v", err)
	}
	r.held = make(chan struct{})
	gone, leave := context.WithCancel(t.Context())
	asked := make(chan error, 1)
	go func() { asked <- r.s.db.PingContext(gone) }()
	<-r.began
	leave()
	if err := <-asked; !errors.Is(err, context.Canceled) {
		t.Errorf("a request that left: %v", err)
	}
	closed := make(chan error, 1)
	go func() { closed <- r.Close() }()
	select {
	case err := <-closed:
		t.Errorf("the close was back before the opening: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(r.held)
	if err := <-closed; err != nil {
		t.Errorf("the close: %v", err)
	}
	if _, err := r.s.hot.Connect(t.Context()); err == nil {
		t.Error("a connection was opened after the close")
	}
	opens(t, r.s.hot.path)
}

// A swap whose close never returned tells so, and neither a request nor
// another swap opens or replaces the file.
//
// What it costs when this fails: skein-database stays with a database that
// answers nothing, or a second DuckDB opens a file the first still holds.
func TestACloseThatNeverReturnedIsTold(t *testing.T) {
	t.Parallel()
	s, path, release := hanging(t)
	var told []error
	s.hot.tell.Store(new(func(err error) { told = append(told, err) }))
	swap := func(what string) {
		put := false
		_, err := s.hot.swap(s.db, time.Now().Add(time.Second), func() error { put = true; return nil })
		if put || !errors.Is(err, spec.ErrNotClosed) {
			t.Errorf("%s: put %v, %v, want nothing put and %v", what, put, err, spec.ErrNotClosed)
		}
	}
	swap("the swap")
	swap("a second one")
	if err := s.db.PingContext(t.Context()); !errors.Is(err, spec.ErrNotClosed) || !strings.Contains(err.Error(), path) {
		t.Errorf("a request after it: %v, want %v and its path", err, spec.ErrNotClosed)
	}
	if len(told) != 1 || !errors.Is(told[0], spec.ErrNotClosed) {
		t.Errorf("told %v, want %v once", told, spec.ErrNotClosed)
	}
	release()
}
