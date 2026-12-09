package ddl_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// every relation is a foreign key in PostgreSQL, once,
// checked at commit, but the ones ddl.Unenforced names with their reason;
// each of those names a relation, and each key's target is its table's
// primary key, as a REFERENCES needs.
//
// What it costs when this fails: a relation the diagram draws that no
// store holds, so an orphan row goes in unrefused; or a key on a column
// that is not its target's key, and PostgreSQL refuses the table's
// CREATE with "there is no unique constraint matching given keys".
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
	src, err := ddl.Render(ddl.Postgres, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(src, " REFERENCES "); got != want {
		t.Errorf("PostgreSQL writes %d REFERENCES, for %d relations of which %d are unenforced", got, len(record.Relations), len(ddl.Unenforced))
	}
	if got := strings.Count(src, " DEFERRABLE INITIALLY DEFERRED"); got != want {
		t.Errorf("PostgreSQL defers %d keys of %d", got, want)
	}
	duck, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(duck, " REFERENCES ") || strings.Contains(duck, "FOREIGN KEY") {
		t.Error("DuckDB writes a foreign key, which it would check at each statement, never at commit")
	}
	refs, err := ddl.References(record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	if got := len(refs); got != want {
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
