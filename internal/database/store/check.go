//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Check reads every column of every row of the fleet's database, one table
// after another, and answers each table's rows, or why they can't be read.
// DuckDB holds each block it reads to its checksum. It writes nothing, and
// does not wait in the writer's queue.
func (w *Writer) Check(ctx context.Context) (spec.DatabaseChecked, error) { return check(ctx, w.s.db) }

// Check is a Writer's Check, of the machine's database.
func (m *Machine) Check(ctx context.Context) (spec.DatabaseChecked, error) { return check(ctx, m.db) }

func check(ctx context.Context, db *sql.DB) (spec.DatabaseChecked, error) {
	names, err := tablesOf(ctx, db)
	if err != nil {
		return spec.DatabaseChecked{}, fmt.Errorf("list the tables: %w", err)
	}
	got := spec.DatabaseChecked{Tables: make([]spec.CheckedTable, 0, len(names))}
	for _, name := range names {
		t := spec.CheckedTable{Table: name}
		var all sql.NullString // a row's hash takes every column, which a count alone skips
		err := db.QueryRowContext(ctx, `SELECT count(*), CAST(bit_xor(hash(t)) AS VARCHAR) FROM "`+
			strings.ReplaceAll(name, `"`, `""`)+`" t`).Scan(&t.Rows, &all)
		if ctx.Err() != nil {
			return spec.DatabaseChecked{}, ctx.Err() // stopped, which says nothing of the table
		}
		if err != nil {
			t.Error = err.Error()
		}
		got.Tables = append(got.Tables, t)
	}
	return got, nil
}

// tablesOf are db's tables, by name.
func tablesOf(ctx context.Context, db *sql.DB) (_ []string, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tx.Rollback()) }() // it only reads
	return tableNames(ctx, tx)
}
