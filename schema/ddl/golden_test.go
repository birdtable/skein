package ddl_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// The golden files are the record schema's DDL, each dialect, and the
// queries that check its relations where DuckDB holds no key, as the code
// renders it now: task schema-ddl writes them again, and a column, type,
// key, index or CHECK list that changes is a diff in review. The oracle
// files (schema/record's testdata/columns and postgres-expected.sql) stay
// the independent check of the columns; these are the check of the rest.
// A stale file is named with its first differing line, and so is one that
// is missing, as the generator's -check names them.
//
// What it costs when this fails: a change to the schema lands without its
// DDL in the diff, and a store creates tables no reviewer read.
func TestGolden(t *testing.T) {
	t.Parallel()
	files, err := ddl.Goldens()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"postgres.sql", "duckdb.sql", "references.sql"} {
		if files[name] == "" {
			t.Errorf("the goldens have no %s, or it is empty", name)
		}
	}
	if len(files) != 3 {
		t.Fatalf("the goldens are %d files, want 3", len(files))
	}
	if err := ddl.Check(os.DirFS("testdata")); err != nil { // the test runs in schema/ddl
		t.Error(err)
	}

	// The control: a golden with one type changed, and a folder with none.
	edited := fstest.MapFS{}
	for name, s := range files {
		if name == "postgres.sql" {
			s = strings.Replace(s, " TEXT,", " BIGINT,", 1)
		}
		edited[name] = &fstest.MapFile{Data: []byte(s)}
	}
	if err := ddl.Check(edited); err == nil || !strings.Contains(err.Error(), "postgres.sql is stale") || !strings.Contains(err.Error(), `golden "`) || strings.Contains(err.Error(), "duckdb.sql") {
		t.Errorf("a hand-edited postgres.sql: %v, want it alone named stale with its line", err)
	}
	if err := ddl.Check(fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "postgres.sql") || !strings.Contains(err.Error(), "duckdb.sql") || !strings.Contains(err.Error(), "references.sql") {
		t.Errorf("an empty folder: %v, want every file named", err)
	}
}

// Rendering the registry twice gives the same bytes, and so does
// rendering its tables in another order: the tables go by name, and each
// one's columns and indexes in the order its definition gives them, never
// a map's.
//
// What it costs when this fails: the same schema renders to a different
// file from run to run, so a generated schema never compares equal to the
// one committed, and a store's migration check sees a change that is none.
func TestDeterministic(t *testing.T) {
	t.Parallel()
	tables := record.Tables()
	if len(tables) == 0 {
		t.Fatal("the registry holds no table, so this checked nothing")
	}
	for _, d := range []ddl.Dialect{ddl.Postgres, ddl.DuckDB} {
		first, err := ddl.Render(d, tables)
		if err != nil {
			t.Fatal(err)
		}
		reversed := slices.Clone(tables)
		slices.Reverse(reversed)
		for i, in := range [][]record.Table{tables, reversed} {
			again, err := ddl.Render(d, in)
			if err != nil {
				t.Fatal(err)
			}
			if again != first {
				t.Errorf("%T: render %d differs from the first:\n%s\nwant:\n%s", d, i+2, again, first)
			}
		}
	}
}
