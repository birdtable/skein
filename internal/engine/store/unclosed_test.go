//go:build cgo

package store

import (
	"errors"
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
