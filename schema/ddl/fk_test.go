package ddl_test

import (
	"database/sql"
	"regexp"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // the store's own driver, in this test alone

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// a store built from the SQLite DDL, foreign_keys on as the
// index opens it, refuses a step whose session is not there when the
// transaction commits, and takes the same step when its session, and the
// source and machine behind that, come later in the same transaction.
//
// What it costs when this fails: a step names a session no row holds, and
// every join from the step to its session drops it unseen; or, without the
// deferral, a feeder must write each parent before its child, and a batch
// in the order a transcript gives fails.
func TestForeignKeysAreEnforced(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	src, err := ddl.Render(ddl.SQLite, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // one connection, so one in-memory database
	if _, err := db.ExecContext(ctx, src); err != nil {
		t.Fatalf("SQLite refuses the rendered DDL: %v", err)
	}
	tables := map[string]record.Table{}
	for _, tb := range record.Tables() {
		tables[tb.Name] = tb
	}
	insert := func(tx *sql.Tx, table string, set map[string]any) error {
		cols, args := row(tables[table], set)
		q := "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (?" + strings.Repeat(", ?", len(cols)-1) + ")" //nolint:gosec // the table and columns are the schema's own names; the values are bound
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		table string
		set   map[string]any
	}{
		{"steps", map[string]any{"id": "p-1", "session_id": "s-1", "source_id": 1}},
		{"sessions", map[string]any{"id": "s-1", "kind": "main", "source_id": 1}},
		{"sources", map[string]any{"id": 1, "machine": "box"}},
		{"machines", map[string]any{"machine": "box"}},
	} {
		if err := insert(tx, r.table, r.set); err != nil {
			_ = tx.Rollback()
			t.Fatalf("a %s row before its parent, inside the transaction: %v", r.table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("a step whose session came in the same transaction is refused at commit: %v", err)
	}

	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := insert(tx, "steps", map[string]any{"id": "p-2", "session_id": "s-none", "source_id": 1}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("a step is refused before commit, so the key is not deferred: %v", err)
	}
	if err := tx.Commit(); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Errorf("a step with no session commits: %v", err)
	}
}

// firstAllowed is the first word of a CHECK's IN list.
var firstAllowed = regexp.MustCompile(`IN \('([^']*)'`)

// aMinute is a minute's start, 14 November 2023 22:13 UTC, in milliseconds.
const aMinute int64 = 1699999980000

// row is a row of tb: set's values, and a value of its type for every
// other column that may not be NULL and has no DEFAULT: text the first
// word its CHECK's list allows, or else x, and an integer and a time a
// minute's start in milliseconds, which every CHECK on a time takes. An
// anchors row holds a receipt, as its CHECK wants one or a reason.
func row(tb record.Table, set map[string]any) (cols []string, args []any) {
	for _, c := range tb.Columns {
		v, ok := set[c.Name]
		if !ok && tb.Name == "anchors" && c.Name == "receipt_pointer" {
			v, ok = "x", true
		}
		if !ok && (c.Nullable || c.Default != nil) {
			continue
		}
		if !ok {
			v = map[record.Type]any{record.Text: "x", record.JSON: "{}", record.Integer: aMinute, record.Time: aMinute, record.Duration: 60000,
				record.Real: 0.0, record.Decimal: 0.0, record.Blob: []byte{0}, record.Bool: 0, record.TextList: "[]"}[c.Type]
		}
		if m := firstAllowed.FindStringSubmatch(c.Check); !ok && m != nil && c.Type == record.Text {
			v = m[1]
		}
		cols, args = append(cols, `"`+c.Name+`"`), append(args, v)
	}
	return cols, args
}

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
