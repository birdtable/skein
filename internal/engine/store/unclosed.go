//go:build cgo

package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// unclosed counts, by path, the closes that have not returned. DuckDB may
// still hold such a file, so it is neither opened nor restored over
// (checkClosed).
var unclosed = struct { //nolint:gochecknoglobals // the file is the process's, whoever opened it
	sync.Mutex
	paths map[string]int
}{paths: map[string]int{}}

// closeAt runs shut, the close of the database at path, and is what it
// said, or, where it has not returned within wait, ErrNotClosed: shut runs
// on. path is refused from before shut runs until it returns. A database in
// memory, "", has no file to refuse.
func closeAt(path string, wait time.Duration, shut func() error) error {
	var key string
	if path != "" {
		key = closedKey(path)
		unclosed.Lock()
		unclosed.paths[key]++
		unclosed.Unlock()
	}
	done := make(chan error, 1)
	go func() {
		err := shut()
		if key != "" {
			unclosed.Lock()
			if unclosed.paths[key]--; unclosed.paths[key] <= 0 {
				delete(unclosed.paths, key)
			}
			unclosed.Unlock()
		}
		done <- err
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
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

// checkClosed is ErrNotClosed where a close of the file at path has not
// returned, by whatever name path gives it: another case, a short name or a
// link is the same file.
func checkClosed(path string) error {
	if path == "" {
		return nil
	}
	key := closedKey(path)
	unclosed.Lock()
	defer unclosed.Unlock()
	if len(unclosed.paths) == 0 {
		return nil
	}
	is, err := os.Stat(key)
	for held := range unclosed.paths {
		same := held == key
		if !same && err == nil {
			if h, herr := os.Stat(held); herr == nil {
				same = os.SameFile(is, h)
			}
		}
		if same {
			return fmt.Errorf("%w, so it is not opened or replaced: %s", spec.ErrNotClosed, path)
		}
	}
	return nil
}

// closeBounded is closeOnce for the database at path, given up on after wait.
func closeBounded(path string, wait time.Duration, db *sql.DB) error {
	return closeAt(path, wait, func() error { return closeOnce(db) })
}
