package ddl_test

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// Rendering the registry twice gives the same bytes, and so does
// rendering its tables in another order: the tables go by name, and each
// one's columns and indexes in the order its definition gives them, never
// a map's. internal/index's TestSQLiteRendersEveryTable creates what this
// renders in SQLite, and fk_test.go runs its keys; the driver stays out of
// this package's code, in tests alone.
//
// What it costs when this fails: the same schema renders to a different
// file from run to run, so a generated schema never compares equal to the
// one committed, and a store's migration check sees a change that is none.
func TestDeterministic(t *testing.T) {
	tables := record.Tables()
	if len(tables) == 0 {
		t.Fatal("the registry holds no table, so this checked nothing")
	}
	first, err := ddl.Render(ddl.SQLite, tables)
	if err != nil {
		t.Fatal(err)
	}
	reversed := slices.Clone(tables)
	slices.Reverse(reversed)
	for i, in := range [][]record.Table{tables, reversed} {
		again, err := ddl.Render(ddl.SQLite, in)
		if err != nil {
			t.Fatal(err)
		}
		if again != first {
			t.Errorf("render %d differs from the first:\n%s\nwant:\n%s", i+2, again, first)
		}
	}
}
