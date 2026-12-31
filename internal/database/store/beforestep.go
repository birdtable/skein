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

	atomicfile "github.com/birdtable/go-files/write"
	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// beforeStep follows a database's file name on the copy kept of it before it
// was stepped, before the record version the copy is at.
const beforeStep = ".before-step-"

// keptBefore is how many such copies of one database are kept, the highest
// versions: the one a finished update left, and the one before it, which a
// stop between two steps needs.
const keptBefore = 2

// openLive opens the database at path on share, stepped through all, the steps
// of sc. One already there that has a step to take is copied whole beside
// itself first, while closed: with no copy no step is made, and where a step
// fails the copy takes the database's place again, so the skein that wrote it
// still opens it.
func openLive(ctx context.Context, path string, share spec.DatabaseShare, sc scope, all []migrate.Step) (*sql.DB, *preparing, error) {
	_, serr := os.Stat(path)
	if serr != nil && !errors.Is(serr, fs.ErrNotExist) {
		return nil, nil, serr
	}
	db, hot, err := connectHot(ctx, path, share)
	if err != nil {
		return nil, nil, err
	}
	var kept string
	if serr == nil {
		at, holds, err := versionOf(ctx, db)
		if err != nil {
			return nil, nil, errors.Join(err, db.Close())
		}
		if holds && at < len(all) {
			if err := closeBounded(path, hot.within(), db); err != nil {
				return nil, nil, fmt.Errorf("close it for a copy before it is stepped: %w", err)
			}
			if kept, err = keepBefore(path, at); err != nil {
				return nil, nil, fmt.Errorf("it is at record version %d and was not stepped to %d, as it could not be copied first: %w", at, len(all), err)
			}
			if db, hot, err = connectHot(ctx, path, share); err != nil {
				return nil, nil, err
			}
		}
	}
	err = makeLive(ctx, db, sc, all)
	if err == nil {
		if kept != "" {
			err = dropBefore(path)
		}
		if err == nil {
			return db, hot, nil
		}
		return nil, nil, errors.Join(err, db.Close())
	}
	if kept == "" {
		return nil, nil, errors.Join(err, db.Close())
	}
	if cerr := closeBounded(path, hot.within(), db); errors.Is(cerr, spec.ErrNotClosed) {
		return nil, nil, errors.Join(err, cerr, fmt.Errorf("the database as it was is at %s", kept))
	}
	if perr := putBefore(kept, path); perr != nil {
		return nil, nil, errors.Join(err, fmt.Errorf("the database as it was is at %s, and could not be put back: %w", kept, perr))
	}
	return nil, nil, fmt.Errorf("the database was put back as it was before the step: %w", err)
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
// over an older copy of the same version. A log still there holds writes the
// file does not, so then nothing is copied.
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
	return kept, atomicfile.FileFrom(kept, f, atomicfile.Mode(0o600))
}

// putBefore gives the copy kept the place of the closed database at path. The
// log goes first: left behind, it would be replayed onto the copy.
func putBefore(kept, path string) error {
	if err := os.Remove(path + ".wal"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return move(kept, path)
}

// dropBefore removes the copies of the database at path past keptBefore,
// the lowest versions first.
func dropBefore(path string) error {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	var at []int
	for _, e := range entries {
		if v, ok := strings.CutPrefix(e.Name(), filepath.Base(path)+beforeStep); ok {
			if n, err := strconv.Atoi(v); err == nil {
				at = append(at, n)
			}
		}
	}
	slices.Sort(at)
	for _, n := range at[:max(0, len(at)-keptBefore)] {
		if err := os.Remove(path + beforeStep + strconv.Itoa(n)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
