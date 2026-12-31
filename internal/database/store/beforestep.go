//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/confine"
	atomicfile "github.com/birdtable/go-files/write"
	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// beforeStep follows a database's file name on the copy kept of it before it
// was stepped, before the record version the copy is at.
const beforeStep = ".before-step-"

// openLive opens the database at path on share, stepped to the record's
// version of sc (openStepped, makeLive).
func openLive(ctx context.Context, path string, share spec.DatabaseShare, sc scope) (*sql.DB, *preparing, error) {
	all, err := steps(sc)
	if err != nil {
		return nil, nil, err
	}
	return openStepped(ctx, path, share, len(all), func(ctx context.Context, db *sql.DB) error { return makeLive(ctx, db, sc) })
}

// openStepped opens the database at path on share, stepped to version last by
// step. One already there that has a step to take is copied whole beside
// itself first, while closed: with no copy no step is made, and where a step
// fails the copy takes the database's place again, so the skein that wrote it
// still opens it.
func openStepped(ctx context.Context, path string, share spec.DatabaseShare, last int, step func(context.Context, *sql.DB) error) (*sql.DB, *preparing, error) {
	kept, err := keptFirst(ctx, path, share, last)
	if err != nil {
		return nil, nil, err
	}
	db, hot, err := connectHot(ctx, path, share)
	if err != nil {
		return nil, nil, err
	}
	if err := step(ctx, db); err != nil {
		if kept == "" {
			return nil, nil, errors.Join(err, db.Close())
		}
		return nil, nil, undone(kept, path, err, closeBounded(path, hot.within(), db))
	}
	return db, hot, nil
}

// keptFirst is the copy it kept of the database at path, "" where none is
// there or it has no step to take up to last. The database is closed again.
func keptFirst(ctx context.Context, path string, share spec.DatabaseShare, last int) (string, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	db, hot, err := connectHot(ctx, path, share)
	if err != nil {
		return "", err
	}
	at, holds, err := versionOf(ctx, db)
	if err := errors.Join(err, closeBounded(path, hot.within(), db)); err != nil {
		return "", err
	}
	if !holds || at >= last {
		return "", nil
	}
	kept, err := keepBefore(path, at)
	if err != nil {
		return "", fmt.Errorf("%w: it is at version %d and could not be copied before its step to %d: %w", spec.ErrNotStepped, at, last, err)
	}
	return kept, nil
}

// undone puts kept back in the place of the database at path, whose step
// failed with why and whose close with closed, and is what to say of it.
func undone(kept, path string, why, closed error) error {
	if errors.Is(closed, spec.ErrNotClosed) {
		return errors.Join(spec.ErrNotStepped, why, closed, fmt.Errorf("the database as it was is at %s", kept))
	}
	if err := putBefore(kept, path); err != nil {
		return errors.Join(spec.ErrNotStepped, why, fmt.Errorf("the database as it was is at %s, and could not be put back: %w", kept, err))
	}
	return fmt.Errorf("%w, and was put back as it was: %w", spec.ErrNotStepped, why)
}

// versionOf is the record version db is at, 0 for one from before versions,
// and whether it holds any table.
func versionOf(ctx context.Context, db *sql.DB) (at int, holds bool, err error) {
	var tables, versioned int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (table_name = ?) FROM information_schema.tables
		WHERE table_catalog = current_database() AND table_schema = 'main'`, migrate.Table).Scan(&tables, &versioned); err != nil {
		return 0, false, fmt.Errorf("read its tables: %w", err)
	}
	if versioned == 0 {
		return 0, tables > 0, nil
	}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM `+migrate.Table).Scan(&at); err != nil {
		return 0, false, fmt.Errorf("read its record version: %w", err)
	}
	return at, true, nil
}

// keepBefore copies the closed database at path, at version at, beside itself,
// over an older copy of the same version, and removes the copies dropBefore
// names. A log still there holds writes the file does not, so then
// nothing is copied.
func keepBefore(path string, at int) (kept string, err error) {
	if _, err := os.Lstat(path + ".wal"); err == nil {
		return "", fmt.Errorf("its log %s.wal is still there after its close", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	kept = path + beforeStep + strconv.Itoa(at)
	if err := atomicfile.FileFrom(kept, f, atomicfile.Mode(0o600)); err != nil {
		return "", err
	}
	return kept, dropBefore(path, at)
}

// putBefore gives the copy kept the place of the closed database at path. The
// log goes first: left behind, it would be replayed onto the copy.
func putBefore(kept, path string) error {
	if err := removeFile(path + ".wal"); err != nil {
		return err
	}
	return move(kept, path)
}

// dropBefore removes the copies of the database at path but two: the one just
// made, of version made, and of the others the highest version, which a stop
// between two steps needs. The one just made stays whatever the others are: a
// database put back from an older backup is below copies already there, and
// its step is undone from its own.
func dropBefore(path string, made int) error {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	var others []int
	for _, e := range entries {
		if v, ok := strings.CutPrefix(e.Name(), filepath.Base(path)+beforeStep); ok {
			if n, err := strconv.Atoi(v); err == nil && n != made {
				others = append(others, n)
			}
		}
	}
	slices.Sort(others)
	for _, n := range others[:max(0, len(others)-1)] {
		if err := removeFile(path + beforeStep + strconv.Itoa(n)); err != nil {
			return err
		}
	}
	return nil
}

// removeFile removes the file at path, where one is there. One another
// process holds open is tried again for a moment (confine.Remove).
func removeFile(path string) (err error) {
	in, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	if err := confine.Remove(in, filepath.Base(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
