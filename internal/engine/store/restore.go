//go:build cgo

package store

// A restore puts a backup in a database's place. The database must be closed:
// only the process that holds it may call this, after closing it. The backup
// is copied beside the database and opened there before anything is moved, so
// a file that is no database changes nothing and the backup is never written
// to. The replaced database is kept, with its log, under a name of its own.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	atomicfile "github.com/birdtable/go-files/write"
)

// What follows a database's file name while a restore's copy is checked, and
// on the database a restore replaced, before the moment of the restore.
const (
	restorePart = ".restore-part"
	replaced    = ".replaced-"
)

// Restore puts the backup file in the place of the closed database at path,
// as of at. kept is where the replaced database went, "" where there was
// none. The new database takes the old one's name in one step.
func Restore(ctx context.Context, backup, path string, at time.Time) (kept string, err error) {
	part := path + restorePart
	if err := removePart(part); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, removePart(part)) }()
	if err := checkedCopy(ctx, backup, part); err != nil {
		return "", fmt.Errorf("restore %s from %s: %w", path, backup, err)
	}
	if kept, err = keepAside(path, at); err != nil {
		return "", err
	}
	if err := replaceWhole(path, part, atomicfile.Mode(0o600)); err != nil {
		return kept, fmt.Errorf("restore %s: %w", path, err)
	}
	return kept, nil
}

// checkedCopy copies backup to part and opens and closes it as a database,
// which gives it any table added since the backup was made.
func checkedCopy(ctx context.Context, backup, part string) error {
	if err := replaceWhole(part, backup, atomicfile.NoReplace(), atomicfile.Mode(0o600)); err != nil {
		return err
	}
	s, err := Open(ctx, part)
	if err != nil {
		return err
	}
	return s.Close()
}

// replaceWhole writes what from holds to the name to, whole or not at all.
func replaceWhole(to, from string, how ...atomicfile.Option) (err error) {
	f, err := os.Open(filepath.Clean(from))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return atomicfile.FileFrom(to, f, how...)
}

// keepAside gives the database at path a second name and moves its log to go
// with it: a log left behind would be replayed onto the restored file.
func keepAside(path string, at time.Time) (string, error) {
	kept := path + replaced + at.UTC().Format("20060102T150405Z")
	linked := os.Link(path, kept)
	if linked != nil && !errors.Is(linked, fs.ErrNotExist) {
		return "", fmt.Errorf("keep the database %s a restore replaces: %w", path, linked)
	}
	if linked != nil {
		kept = ""
	}
	log := path + ".wal"
	switch err := replaceWhole(path+replaced+at.UTC().Format("20060102T150405Z")+".wal", log, atomicfile.NoReplace(), atomicfile.Mode(0o600)); {
	case errors.Is(err, fs.ErrNotExist):
		return kept, nil
	case err != nil:
		return kept, fmt.Errorf("keep the log of the database %s: %w", path, err)
	}
	if err := os.Remove(log); err != nil {
		return kept, fmt.Errorf("remove the log of the database %s: %w", path, err)
	}
	return kept, nil
}
