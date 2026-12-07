//go:build cgo

package store

// A backup is one file holding a whole database as it was at one moment,
// made by the process that holds the database, as no other may open it.
// DuckDB copies the database, in one transaction, into a part file in the
// database's own folder, and the part is then written to the backup's name
// whole or not at all. The database's own file is never read byte by byte:
// closing a second descriptor on it would drop the lock the system holds it
// by for this process.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	atomicfile "github.com/birdtable/go-files/write"
)

// backingUp lets one backup run at a time in this process, so a part file
// found under its name is one a stopped process left.
var backingUp sync.Mutex //nolint:gochecknoglobals // one copy of one database at a time, whichever database

// The part file's name after the database's, and the name the copy is
// attached under while it is made.
const (
	partSuffix = ".backup-part"
	partName   = "skein_backup"
)

// Backup writes the whole database to dest, a name not taken in a folder
// that is there, while writes go on: the copy holds every write committed
// before it began and no part of any other. A stop at any moment leaves
// dest whole or not there. Close waits for a backup under way.
func (w *Writer) Backup(ctx context.Context, dest string) error {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return ErrClosed
	}
	return backup(ctx, w.s.db, dest, w.reading)
}

// Backup writes the machine's whole database to dest, as a Writer's does.
func (m *Machine) Backup(ctx context.Context, dest string) error {
	return backup(ctx, m.db, dest, nil)
}

// backup is Backup of db. reading, where set, is what dest is written from,
// given the part file: the tests stop the process inside it.
func backup(ctx context.Context, db *sql.DB, dest string, reading func(io.Reader) io.Reader) (err error) {
	switch _, serr := os.Lstat(dest); {
	case serr == nil:
		return fmt.Errorf("back up to %s: %w", dest, fs.ErrExist)
	case !errors.Is(serr, fs.ErrNotExist):
		return fmt.Errorf("back up to %s: %w", dest, serr)
	}
	backingUp.Lock()
	defer backingUp.Unlock()
	c, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("back up to %s: %w", dest, err)
	}
	defer func() { err = errors.Join(err, c.Close()) }()
	var name string
	var path sql.NullString
	if err := c.QueryRowContext(ctx, `SELECT database_name, path FROM duckdb_databases() WHERE database_name = current_database()`).
		Scan(&name, &path); err != nil {
		return fmt.Errorf("find the database to back up: %w", err)
	}
	if path.String == "" {
		return errors.New("a database in memory has no backup")
	}
	part := path.String + partSuffix
	if err := removePart(part); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, removePart(part)) }()
	if err := copyDatabase(ctx, c, name, part); err != nil {
		return fmt.Errorf("copy the database at %s: %w", path.String, err)
	}
	f, err := os.Open(filepath.Clean(part))
	if err != nil {
		return fmt.Errorf("read the copy of %s: %w", path.String, err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	var src io.Reader = f
	if reading != nil {
		src = reading(f)
	}
	if err := atomicfile.FileFrom(dest, src, atomicfile.NoReplace(), atomicfile.Mode(0o600)); err != nil {
		return fmt.Errorf("write the backup %s: %w", dest, err)
	}
	return nil
}

// copyDatabase copies the database name into a new one at part, on c, in one
// transaction, so what it reads of every table is of one moment. The copy is
// detached, which writes it out whole, however the copy ended.
func copyDatabase(ctx context.Context, c *sql.Conn, name, part string) (err error) {
	// ATTACH takes no bound value: the path is quoted as a string literal.
	if _, err := c.ExecContext(ctx, "ATTACH '"+strings.ReplaceAll(part, "'", "''")+"' AS "+partName); err != nil {
		return err
	}
	defer func() {
		_, derr := c.ExecContext(context.WithoutCancel(ctx), "DETACH "+partName)
		err = errors.Join(err, derr)
	}()
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	if _, err := tx.ExecContext(ctx, `COPY FROM DATABASE "`+strings.ReplaceAll(name, `"`, `""`)+`" TO `+partName); err != nil { //nolint:gosec // an identifier the database itself gave, quoted
		return err
	}
	return tx.Commit()
}

// removePart removes a part file and its log, where they are.
func removePart(part string) error {
	var errs []error
	for _, p := range []string{part, part + ".wal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove the part of a backup: %w", err))
		}
	}
	return errors.Join(errs...)
}
