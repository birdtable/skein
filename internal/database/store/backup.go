//go:build cgo

package store

// A backup is one file holding a whole database as it was at one moment,
// made by the process that holds the database, as no other may open it.
// The database is copied from one snapshot into a part file in its own
// folder (copy.go), and the part is then written to the backup's name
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
	"time"

	atomicfile "github.com/birdtable/go-files/write"
)

// partSuffix is the part file's name after the database's.
const partSuffix = ".backup-part"

// Backup writes the whole database to dest, a name not taken in a folder
// that is there, while writes go on: the copy holds every write committed
// before it began and no part of any other. A stop at any moment leaves
// dest whole or not there. It waits for any other backup or compaction to
// end, and Close waits for a backup under way, not for one that waits.
func (w *Writer) Backup(ctx context.Context, dest string) (err error) {
	done, err := copyTurn(ctx)
	if err != nil {
		return err
	}
	defer done()
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return ErrClosed
	}
	end := w.s.hot.whole(w.s.db)
	defer func() { err = errors.Join(err, end(ctx)) }()
	return backup(ctx, w.s.db, dest, w.reading)
}

// Backup writes the machine's whole database to dest, as a Writer's does.
func (m *Machine) Backup(ctx context.Context, dest string) (err error) {
	done, err := copyTurn(ctx)
	if err != nil {
		return err
	}
	defer done()
	end := m.hot.whole(m.db)
	defer func() { err = errors.Join(err, end(ctx)) }()
	return backup(ctx, m.db, dest, nil)
}

// backup is Backup of db, in the copy's turn. reading, where set, is what dest is written from,
// given the part file: the tests stop the process inside it.
func backup(ctx context.Context, db *sql.DB, dest string, reading func(io.Reader) io.Reader) (err error) {
	switch _, serr := os.Lstat(dest); {
	case serr == nil:
		return fmt.Errorf("back up to %s: %w", dest, fs.ErrExist)
	case !errors.Is(serr, fs.ErrNotExist):
		return fmt.Errorf("back up to %s: %w", dest, serr)
	}
	c, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("back up to %s: %w", dest, err)
	}
	defer func() { err = errors.Join(err, c.Close()) }()
	var path sql.NullString
	if err := c.QueryRowContext(ctx, `SELECT path FROM duckdb_databases() WHERE database_name = current_database()`).
		Scan(&path); err != nil {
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
	if err := copyDatabase(ctx, c, part); err != nil {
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

// copyDatabase copies the database c is on into a new one at part, from
// one snapshot (copy.go), and closes the copy, which writes it out whole.
func copyDatabase(ctx context.Context, c *sql.Conn, part string) (err error) {
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	if err := exportDatabase(ctx, tx, part+exportSuffix); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	copied, err := importDatabase(ctx, part, part+exportSuffix, copyShares())
	if err != nil {
		return err
	}
	return closeBounded(part, closeWait+time.Second, copied)
}

// removePart removes a part file, its log and the folder it was written
// out to, where they are.
func removePart(part string) error {
	return errors.Join(removeExport(part), removeCopy(part))
}

// removeCopy removes a part file and its log, where they are.
func removeCopy(part string) error {
	var errs []error
	for _, p := range []string{part, part + ".wal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove the part of a backup: %w", err))
		}
	}
	return errors.Join(errs...)
}
