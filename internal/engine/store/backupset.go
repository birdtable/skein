//go:build cgo

package store

// The backups of one database in one folder: each file named for the
// database and the moment it was taken, so the last one's age and place are
// read from the folder, and only a file so named is ever removed.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A Backer backs its database up to one file: a Writer, or the Machine.
type Backer interface {
	Backup(ctx context.Context, dest string) error
}

var (
	_ Backer = (*Writer)(nil)
	_ Backer = (*Machine)(nil)
)

// A BackupFile is one backup found in a folder, and when it was taken.
type BackupFile struct {
	Path string
	At   time.Time
}

// What follows a database's name and a hyphen in a backup's file name: the
// moment, in UTC, to the second.
const backupStamp = "20060102T150405Z.duckdb"

// Backups is the backups of the database name in folder, newest first. A
// file named any other way is not one, whatever it holds.
func Backups(folder, name string) ([]BackupFile, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("read the backups of %s: %w", name, err)
	}
	var found []BackupFile
	for _, e := range entries {
		stamp, ours := strings.CutPrefix(e.Name(), name+"-")
		if !ours || !e.Type().IsRegular() {
			continue
		}
		at, err := time.Parse(backupStamp, stamp)
		if err != nil {
			continue
		}
		found = append(found, BackupFile{Path: filepath.Join(folder, e.Name()), At: at})
	}
	slices.SortFunc(found, func(a, b BackupFile) int { return b.At.Compare(a.At) })
	return found, nil
}

// BackupInto backs b's database, called name, up into folder, made where it
// is missing, as of at, then removes its backups beyond keep, oldest first, never the one just made.
// Nothing is removed unless the new backup is whole. The path is the new
// backup's, also where an older one could not be removed.
func BackupInto(ctx context.Context, b Backer, folder, name string, at time.Time, keep int) (string, error) {
	if keep < 1 {
		return "", fmt.Errorf("back up %s: keep %d backups, and it must keep at least 1", name, keep)
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", fmt.Errorf("make the folder %s's backups go in: %w", name, err)
	}
	made := filepath.Join(folder, name+"-"+at.UTC().Format(backupStamp))
	if err := b.Backup(ctx, made); err != nil {
		return "", err
	}
	found, err := Backups(folder, name)
	if err != nil {
		return made, err
	}
	older := slices.DeleteFunc(found, func(f BackupFile) bool { return f.Path == made })
	var errs []error
	for _, old := range older[min(len(older), keep-1):] {
		if err := os.Remove(old.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove an old backup of %s: %w", name, err))
		}
	}
	return made, errors.Join(errs...)
}
