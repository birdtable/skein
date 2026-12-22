//go:build cgo

package store

import (
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A database whose close has not returned is neither opened nor restored
// over, and both say so; once the close returns, both go through.
//
// What it costs when this fails: a restore replaces a file DuckDB still
// holds, or a second open of it runs beside the first, and rows are lost.
func TestAPathWhoseCloseHasNotReturnedIsNeitherOpenedNorRestored(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := isolate.TempDir(t)
	path, backup := filepath.Join(dir, "record.duckdb"), filepath.Join(dir, "backup.duckdb")
	for _, p := range []string{path, backup} {
		s, err := Open(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	release := make(chan struct{})
	err := closeAt(path, time.Millisecond, func() error { <-release; return nil })
	if !errors.Is(err, spec.ErrNotClosed) {
		t.Fatalf("a close that does not return: %v, want %v", err, spec.ErrNotClosed)
	}
	if s, err := Open(ctx, path); !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("an open meanwhile: %v %v, want %v", s, err, spec.ErrNotClosed)
	}
	if kept, err := Restore(ctx, backup, path, time.Now()); !errors.Is(err, spec.ErrNotClosed) || kept != "" {
		t.Errorf("a restore meanwhile: kept %q, %v, want %v and nothing moved", kept, err, spec.ErrNotClosed)
	}
	close(release)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for by := time.After(10 * time.Second); ; {
		s, err := Open(ctx, path)
		if err == nil {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
			break
		}
		select {
		case <-by:
			t.Fatalf("an open once the close returned: %v", err)
		case <-tick.C:
		}
	}
	if _, err := Restore(ctx, backup, path, time.Now()); err != nil {
		t.Errorf("a restore once the close returned: %v", err)
	}
}

// hangs is a database's connector whose Close does not return until let is
// closed, and then closes it.
type hangs struct {
	driver.Connector
	let chan struct{}
}

func (h hangs) Close() error {
	<-h.let
	return h.Connector.(io.Closer).Close() //nolint:forcetypeassert // the driver's connector closes
}

// hanging opens a database whose own close does not return until the func it
// gives is called, and waits for no more than a few milliseconds for it.
func hanging(t *testing.T) (s *Store, path string, release func()) {
	t.Helper()
	path = filepath.Join(isolate.TempDir(t), "record.duckdb")
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	let := make(chan struct{})
	s.hot.inner = hangs{Connector: s.hot.inner, let: let}
	s.hot.closeWithin = 20 * time.Millisecond
	return s, path, func() {
		close(let)
		opens(t, path)
	}
}

// opens waits until path is no longer refused, and opens it.
func opens(t *testing.T, path string) {
	t.Helper()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for by := time.After(10 * time.Second); checkClosed(path) != nil; {
		select {
		case <-by:
			t.Fatalf("still refused once the close returned: %v", checkClosed(path))
		case <-tick.C:
		}
	}
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("an open once the close returned: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
}

// A database whose own close hangs says so, and is not opened meanwhile.
//
// What it costs when this fails: a close holds its caller for good, or a
// second open runs beside a file DuckDB still holds.
func TestADatabaseWhoseCloseHangsSaysSoAndIsNotOpened(t *testing.T) {
	t.Parallel()
	s, path, release := hanging(t)
	if err := s.Close(); !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("the close: %v, want %v", err, spec.ErrNotClosed)
	}
	if _, err := Open(t.Context(), path); !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("an open meanwhile: %v, want %v", err, spec.ErrNotClosed)
	}
	release()
}

// A compaction's swap whose close of the file in place hangs puts nothing in
// its place and does not open the file beside it, and neither does anyone.
//
// What it costs when this fails: the writer is held for good, or the file is
// opened or replaced while DuckDB still holds it, and rows are lost.
func TestASwapWhoseCloseHangsNeitherPutsNorOpens(t *testing.T) {
	t.Parallel()
	s, path, release := hanging(t)
	put := false
	swapped, err := s.hot.swap(s.db, time.Now().Add(time.Second), func() error { put = true; return nil })
	if swapped || put || !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("the swap: swapped %v, put %v, %v, want neither and %v", swapped, put, err, spec.ErrNotClosed)
	}
	if _, err := s.db.ExecContext(t.Context(), "SELECT 1"); err == nil {
		t.Error("the file was opened again beside the close that has not returned")
	}
	if _, err := Open(t.Context(), path); !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("an open meanwhile: %v, want %v", err, spec.ErrNotClosed)
	}
	if err := s.Close(); !errors.Is(err, spec.ErrNotClosed) {
		t.Errorf("a close of the store while the swap's close has not returned: %v, want %v", err, spec.ErrNotClosed)
	}
	release()
}

// A file is refused from the moment its close starts, not only once the close
// has taken too long, and by any other name the file has.
//
// What it costs when this fails: an open or a restore runs beside a close, by
// the same path, another case of it or a short name.
func TestAFileBeingClosedIsRefusedByAnyOfItsNames(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path, other := filepath.Join(dir, "record.duckdb"), filepath.Join(dir, "other.duckdb")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, other); err != nil {
		t.Fatal(err)
	}
	began, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- closeAt(path, time.Minute, func() error { close(began); <-release; return nil })
	}()
	<-began
	for _, p := range []string{path, other} {
		if err := checkClosed(p); !errors.Is(err, spec.ErrNotClosed) {
			t.Errorf("%s while the close runs: %v, want %v", filepath.Base(p), err, spec.ErrNotClosed)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := checkClosed(other); err != nil {
		t.Errorf("once it returned: %v", err)
	}
}
