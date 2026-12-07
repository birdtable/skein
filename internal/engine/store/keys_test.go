//go:build cgo

package store

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/record"
)

// Every primary key of the record holds in DuckDB, from the DDL schema/ddl
// renders for it: a row of each table that has one goes in, and the same
// row again, its key the same, is refused as a duplicate key, and is not
// there after.
//
// What it costs when this fails: a fact, an event or a piece of content
// written twice is two rows, every count over it is too high, and nothing
// says so.
func TestEveryPrimaryKeyRefusesItsDuplicateInDuckDB(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	ctx := t.Context()
	n := 0
	for _, tb := range record.Tables() {
		if len(tb.PrimaryKey) == 0 {
			continue
		}
		n++
		q, args := rowInsert(tb, nil)
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Errorf("%s: the first row: %v", tb.Name, err)
			continue
		}
		_, err := db.ExecContext(ctx, q, args...)
		if err == nil || !strings.Contains(err.Error(), "Duplicate key") {
			t.Errorf("%s: the same key %v again answered %v, want a duplicate key refused", tb.Name, tb.PrimaryKey, err)
		}
		var rows int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "`+tb.Name+`"`).Scan(&rows); err != nil || rows != 1 {
			t.Errorf("%s holds %d rows (%v), want the 1", tb.Name, rows, err)
		}
	}
	if n == 0 {
		t.Fatal("no table of the record has a primary key")
	}
}
