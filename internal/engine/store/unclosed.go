//go:build cgo

package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// unclosed counts, by path, the closes that did not return in time and have
// not since. DuckDB may still hold such a file, so it is neither opened nor
// restored over (checkClosed).
var unclosed = struct { //nolint:gochecknoglobals // the file is the process's, whoever opened it
	sync.Mutex
	paths map[string]int
}{paths: map[string]int{}}

// closeAt runs shut, the close of the database at path, and is what it
// said, or, where it has not returned within wait, ErrNotClosed: shut runs
// on, and path stays refused until it returns. A database in memory, "",
// has no file to refuse.
func closeAt(path string, wait time.Duration, shut func() error) error {
	done := make(chan error, 1)
	go func() { done <- shut() }()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
	}
	if path != "" {
		unclosed.Lock()
		unclosed.paths[closedKey(path)]++
		unclosed.Unlock()
		go func() {
			<-done
			unclosed.Lock()
			defer unclosed.Unlock()
			if key := closedKey(path); unclosed.paths[key] > 1 {
				unclosed.paths[key]--
			} else {
				delete(unclosed.paths, key)
			}
		}()
	}
	return fmt.Errorf("%w after %s: %s", spec.ErrNotClosed, wait, path)
}

// closedKey is path as unclosed keeps it: absolute, as connectHot opens it.
func closedKey(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

// checkClosed is ErrNotClosed where a close of the database at path has not
// returned.
func checkClosed(path string) error {
	if path == "" {
		return nil
	}
	unclosed.Lock()
	defer unclosed.Unlock()
	if unclosed.paths[closedKey(path)] > 0 {
		return fmt.Errorf("%w, so it is not opened or replaced: %s", spec.ErrNotClosed, path)
	}
	return nil
}

// closeBounded is closeOnce for the database at path, given up on after
// closeWait and a second more, which leaves closeOnce to say a read holds it.
func closeBounded(path string, db *sql.DB) error {
	return closeAt(path, closeWait+time.Second, func() error { return closeOnce(db) })
}
