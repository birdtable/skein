//go:build cgo

package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
)

// databaseCopy is the database's own table, no part of the record, whose one
// row names this copy of it: made with the database, kept by its backups, left
// out of its exports, and given another name by a restore. A write that was
// sent and never answered is stored once by its row in sent_writes, which a
// restore takes back with the rest, so the copy's name is what tells that it
// was meant for the database a restore replaced.
const databaseCopy = `CREATE TABLE IF NOT EXISTS database_copy (name VARCHAR NOT NULL)`

const copyTable = "database_copy" // the table databaseCopy makes

// nameCopy is the copy's name, given now where it has none.
func nameCopy(ctx context.Context, db *sql.DB) (name string, err error) {
	if _, err := db.ExecContext(ctx, databaseCopy); err != nil {
		return "", fmt.Errorf("make the table of the copy's name: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO database_copy SELECT ? WHERE NOT EXISTS (FROM database_copy)`, rand.Text()); err != nil {
		return "", fmt.Errorf("name the copy: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT name FROM database_copy`).Scan(&name); err != nil {
		return "", fmt.Errorf("read the copy's name: %w", err)
	}
	return name, nil
}

// renameCopy gives the copy another name.
func renameCopy(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, databaseCopy); err != nil {
		return fmt.Errorf("make the table of the copy's name: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM database_copy`); err != nil {
		return fmt.Errorf("drop the copy's name: %w", err)
	}
	_, err := nameCopy(ctx, db)
	return err
}

// CopyName names this copy of the database: another one once a restore has
// replaced it.
func (w *Writer) CopyName() string { return w.copyName }
