//go:build cgo

package store

// A restore puts a backup in a database's place. The database must be closed:
// only the process that holds it may call this, after closing it. The backup
// is copied beside the database and opened there before anything moves, so a
// file that is no database changes nothing and the backup is never written to.
// The database's own log is then folded into it, and the checked copy is moved
// to its name, which takes no room on the disk. So a stop or a failure at any
// moment leaves the old database or the new one whole under that name.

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
// none or the restore failed.
func Restore(ctx context.Context, backup, path string, at time.Time) (string, error) {
	return restore(ctx, backup, path, at, nil, move)
}

// move gives the file at from the name to, over what is there.
func move(from, to string) error {
	return os.Rename(from, to) //nolint:forbidigo // a move of a file already whole, not a write: go-files has none
}

// restore is Restore, with, where set, writing to the checked copy before
// anything moves, and into being the last step: the tests make it fail.
func restore(ctx context.Context, backup, path string, at time.Time, with func(ctx context.Context, part string) error, into func(from, to string) error) (kept string, err error) {
	if err := checkClosed(path); err != nil {
		return "", err
	}
	part := path + restorePart
	if err := removePart(part); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, removePart(part)) }()
	if err := checkedCopy(ctx, backup, part); err != nil {
		return "", fmt.Errorf("restore %s from %s: %w", path, backup, err)
	}
	if with != nil {
		if err := with(ctx, part); err != nil {
			return "", fmt.Errorf("restore %s from %s: %w", path, backup, err)
		}
	}
	if err := fold(ctx, path); err != nil {
		return "", fmt.Errorf("restore %s: %w", path, err)
	}
	aside, had, logged, err := keepAside(path, path+replaced+at.UTC().Format("20060102T150405Z"))
	if err != nil {
		return "", err
	}
	if err := into(part, path); err != nil {
		return "", errors.Join(fmt.Errorf("restore %s: %w", path, err), putBack(path, aside, had, logged))
	}
	if had {
		return aside, nil
	}
	return "", nil
}

// checkedCopy copies backup to part and opens and closes it as a database,
// which gives it any table added since the backup was made. The copy gets a
// name of its own, so no write meant for the replaced database is stored in
// it.
func checkedCopy(ctx context.Context, backup, part string) (err error) {
	f, err := os.Open(filepath.Clean(backup))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := atomicfile.FileFrom(part, f, atomicfile.NoReplace(), atomicfile.Mode(0o600)); err != nil {
		return err
	}
	s, err := Open(ctx, part)
	if err != nil {
		return err
	}
	if err := errors.Join(renameCopy(ctx, s.db), s.Close()); err != nil {
		return err
	}
	return whole(part)
}

// whole refuses a closed copy that still has a log: the file alone is moved,
// so a write still in its log would be lost.
func whole(part string) error {
	_, err := os.Lstat(filepath.Clean(part + ".wal"))
	switch {
	case err == nil:
		return errors.New("the copy's last writes are still in its log")
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return nil
}

// fold opens and closes the database at path where it has a log, which moves
// the log's writes into its file. One that does not open is left as it is,
// for keepAside: it may be why it is being restored. The error is a close
// that has not returned, after which nothing may replace the file.
func fold(ctx context.Context, path string) error {
	if _, err := os.Lstat(path + ".wal"); err == nil {
		if s, err := Open(ctx, path); err == nil {
			_ = s.Close() //nolint:errcheck // a log that stays is moved aside with the database
		}
	}
	return checkClosed(path)
}

// keepAside gives the database at path a second name, aside, and moves a log
// still there to go with it: left behind, it would be replayed onto the
// restored file. aside is first, or where that is taken, as by a restore in the
// same second, first with the lowest number from 2 that is free: nothing is
// written over. had and logged are which of the two there were.
func keepAside(path, first string) (aside string, had, logged bool, err error) {
	aside = first
	for n := 2; ; n++ {
		free, err := bothFree(aside)
		if err != nil {
			return "", false, false, fmt.Errorf("keep the database %s a restore replaces: %w", path, err)
		}
		if free {
			linked := os.Link(path, aside)
			if linked == nil || errors.Is(linked, fs.ErrNotExist) {
				had = linked == nil
				break
			}
			if !errors.Is(linked, fs.ErrExist) {
				return "", false, false, fmt.Errorf("keep the database %s a restore replaces: %w", path, linked)
			}
		}
		aside = fmt.Sprintf("%s-%d", first, n)
	}
	moved := move(path+".wal", aside+".wal")
	if moved != nil && !errors.Is(moved, fs.ErrNotExist) {
		return "", false, false, errors.Join(fmt.Errorf("keep the log of the database %s: %w", path, moved), putBack(path, aside, had, false))
	}
	return aside, had, moved == nil, nil
}

// bothFree is whether no file has the name aside, and none its log's.
func bothFree(aside string) (bool, error) {
	for _, name := range []string{aside, aside + ".wal"} {
		if _, err := os.Lstat(name); err == nil {
			return false, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return true, nil
}

// putBack undoes keepAside: the log goes back to the database, and its second
// name goes.
func putBack(path, aside string, had, logged bool) error {
	var errs []error
	if logged {
		if err := move(aside+".wal", path+".wal"); err != nil {
			errs = append(errs, fmt.Errorf("the log of %s stays at %s.wal: %w", path, aside, err))
		}
	}
	if had {
		if err := os.Remove(aside); err != nil {
			errs = append(errs, fmt.Errorf("remove the second name of %s: %w", path, err))
		}
	}
	return errors.Join(errs...)
}
