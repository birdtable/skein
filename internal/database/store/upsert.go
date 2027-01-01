//go:build cgo

package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

// An upsert puts a row in place of the one its key holds, by two hot
// statements: an UPDATE, then, where no row was there, an INSERT. Nothing
// else writes between the two, since the database has one writer. It says
// what ON CONFLICT DO UPDATE says, for a third of its time on an agent's
// state (hot.go).
type upsert struct{ update, insert string }

// newUpsert is the upsert of a row whose key is the columns keys and whose
// others are cols, each a list as a SELECT has it. update and insert are its
// statements' first words, `UPDATE t SET` and `INSERT INTO t`, spelled out at
// each call: the repo's rules on who writes a table, and on which rows are
// written once, read the table there.
func newUpsert(update, insert, keys, cols string) upsert {
	ks, cs := columnList(keys), columnList(cols)
	return upsert{
		update: hot(update + ` ` + strings.Join(cs, ` = ?, `) + ` = ? WHERE ` + strings.Join(ks, ` = ? AND `) + ` = ?`),
		insert: hot(insert + ` (` + strings.Join(append(slices.Clone(ks), cs...), `, `) + `) VALUES (` +
			strings.Repeat(`?, `, len(ks)+len(cs)-1) + `?)`),
	}
}

// columnList is the columns of list, in its order.
func columnList(list string) []string {
	cols := strings.Split(list, ",")
	for i, c := range cols {
		cols[i] = strings.TrimSpace(c)
	}
	return cols
}

// put puts in tx the row of the key keys, vals its other columns' values.
func (u upsert) put(ctx context.Context, tx *sql.Tx, keys []any, vals ...any) error {
	n, err := affected(tx.ExecContext(ctx, u.update, slices.Concat(vals, keys)...))
	if err != nil || n > 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, u.insert, slices.Concat(keys, vals)...)
	return err
}
