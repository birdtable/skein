//go:build cgo

package store

// A copy of a database, for a backup or a compaction, is made in two
// halves, so the copy's memory is never the database's. The database
// writes what one snapshot of it holds to Parquet files in a folder beside
// its file, row group by row group, in what its own bound gives it; then a
// second DuckDB, opened on the copy's file with copyMemory as its bound,
// reads them in and builds the copy's tables and keys. A primary key's
// index is built in memory and can't be spilled: copied into a database
// attached to the one it copies, it took that database's bound, and a
// machine's database of 3.2 million events ran out of its 128 MiB.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// copyMemory is the bound of the DuckDB that builds a copy, beside the
// database's own bound, for as long as the copy is made: a bound and not a
// reservation, so a copy takes only what its keys need. The machine's
// database at the 512 MiB size limit, 3.2 million events, took between 256
// and 512 MiB.
const copyMemory = "1GiB"

// exportSuffix names the folder, after the copy's file, that the database
// is written to on its way into the copy.
const exportSuffix = ".export"

// exportDatabase writes what tx's snapshot of its database holds, its
// tables, sequences and keys, to the folder dir as Parquet, in what the
// database's own bound gives it.
func exportDatabase(ctx context.Context, tx *sql.Tx, dir string) error {
	// EXPORT takes no bound value: the path is quoted as a string literal.
	if _, err := tx.ExecContext(ctx, "EXPORT DATABASE '"+strings.ReplaceAll(dir, "'", "''")+"' (FORMAT parquet)"); err != nil {
		return fmt.Errorf("write the database out to %s: %w", dir, err)
	}
	return nil
}

// importDatabase makes the database at part from what exportDatabase wrote
// to dir, opened with copyMemory as its bound, and answers it open: its
// file is whole once it is closed.
func importDatabase(ctx context.Context, part, dir string) (*sql.DB, error) {
	db, _, err := connectHot(ctx, part, copyMemory)
	if err != nil {
		return nil, err
	}
	// IMPORT takes no bound value: the path is quoted as a string literal.
	if _, err := db.ExecContext(ctx, "IMPORT DATABASE '"+strings.ReplaceAll(dir, "'", "''")+"'"); err != nil {
		return nil, errors.Join(fmt.Errorf("read the database into its copy: %w", err), closeOnce(db))
	}
	return db, nil
}

// removeExport removes the folder a copy was written out to, where it is.
func removeExport(part string) error {
	dir := filepath.Clean(part + exportSuffix)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove the folder a copy was written out to: %w", err)
	}
	return nil
}
