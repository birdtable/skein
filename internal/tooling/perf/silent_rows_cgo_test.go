//go:build cgo

package perf

import (
	"testing"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The store reads each table of a fleet database and its rows, as the
// fleet's writer wrote them: the events a made-up fleet holds are counted
// under their table, and an empty table is counted as 0.
//
// What it costs when this fails: the rows' budget reads a database as
// holding no rows, and a table's growth is never seen.
func TestTheStoreCountsEachTablesRows(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := smallFleetDB(7)
	c, err := WriteFleetDB(ctx, isolate.TempDir(t), s)
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriter(ctx, c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	rows, err := w.TableRows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows["events"]; got != int64(c.Events) {
		t.Errorf("events: %d rows, want the %d it was written with (%v)", got, c.Events, rows)
	}
	if len(rows) < 5 {
		t.Errorf("tables counted: %v, want every table of the database", rows)
	}
}
