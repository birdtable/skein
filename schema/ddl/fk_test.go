package ddl_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// every relation is a foreign key in both dialects, once,
// checked at commit, but the ones ddl.Unenforced names with their reason;
// each of those names a relation, and each key's target is its table's
// primary key, as a REFERENCES needs.
//
// What it costs when this fails: a relation the diagram draws that no
// store holds, so an orphan row goes in unrefused; or a key on a column
// that is not its target's key, and SQLite refuses every write to the
// table with "foreign key mismatch".
func TestEveryRelationIsAForeignKey(t *testing.T) {
	t.Parallel()
	names := map[string]bool{}
	for _, r := range record.Relations {
		names[relationName(r)] = true
	}
	for name, why := range ddl.Unenforced {
		if !names[name] {
			t.Errorf("Unenforced names %s, which is not a relation", name)
		}
		if why == "" {
			t.Errorf("Unenforced names %s without a reason", name)
		}
	}
	want := len(record.Relations) - len(ddl.Unenforced)
	for _, d := range []struct {
		name    string
		dialect ddl.Dialect
	}{{"SQLite", ddl.SQLite}, {"PostgreSQL", ddl.Postgres}} {
		src, err := ddl.Render(d.dialect, record.Tables())
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(src, " REFERENCES "); got != want {
			t.Errorf("%s writes %d REFERENCES, for %d relations of which %d are unenforced", d.name, got, len(record.Relations), len(ddl.Unenforced))
		}
		if got := strings.Count(src, " DEFERRABLE INITIALLY DEFERRED"); got != want {
			t.Errorf("%s defers %d keys of %d", d.name, got, want)
		}
	}
	duck, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(duck, " REFERENCES ") || strings.Contains(duck, "FOREIGN KEY") {
		t.Error("DuckDB writes a foreign key, which it would check at each statement, never at commit")
	}
	if got := len(ddl.References(record.Tables())); got != want {
		t.Errorf("References are %d queries, for %d keys", got, want)
	}
	for _, k := range ddl.ForeignKeys(record.Tables()) {
		if !slices.Equal(k.RefColumns, record.PrimaryKeys[k.Ref]) {
			t.Errorf("%s(%v) references %s(%v), which is not its primary key %v: name it in Unenforced with why",
				k.Table, k.Columns, k.Ref, k.RefColumns, record.PrimaryKeys[k.Ref])
		}
	}
}

// relationName is r as ddl.Unenforced names it.
func relationName(r record.Relation) string {
	return r.From.Table + "(" + strings.Join(r.From.Columns, ", ") + ") -> " +
		r.To.Table + "(" + strings.Join(r.To.Columns, ", ") + ")"
}
