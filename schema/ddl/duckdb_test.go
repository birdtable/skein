package ddl_test

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // the store's own driver, in this test alone

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// Render(DuckDB, ...) writes every table in DuckDB's own types: a time
// TIMESTAMPTZ, a length of time INTERVAL, a bool BOOLEAN with false or true
// for its default, an amount
// DECIMAL, a list of ids VARCHAR[], a blob BLOB and a free-form field JSON;
// the surrogate key from a sequence made before its table; every name
// DuckDB reserves quoted, in a CHECK too; a CHECK with a number reading a
// time as its milliseconds; and no word of another dialect. Each type of
// the record is written for at least one column, so a type no table uses
// yet is still rendered by the made-up table.
//
// What it costs when this fails: DuckDB refuses the file at its first
// unquoted at or its first STRICT, or takes a time as a plain integer, so
// no store on DuckDB can be made from the record's one definition.
func TestDuckDBRenders(t *testing.T) {
	t.Parallel()
	all, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{`STRICT`, `WITHOUT\s+ROWID`, `BYTEA`, `IDENTITY`, `DEFERRABLE`, `REFERENCES`, `TEXT`, `INTEGER`, `REAL`, `IN \(0, 1\)`} {
		if regexp.MustCompile(`\b` + word).MatchString(all) {
			t.Errorf("the registry's DuckDB DDL holds %s, another dialect's", word)
		}
	}
	for _, must := range []string{
		"CREATE SEQUENCE sources_id_seq;\nCREATE TABLE sources (\n  id BIGINT DEFAULT nextval('sources_id_seq') NOT NULL,",
		`  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),`,
		`  ended_at TIMESTAMPTZ CHECK (ended_at IS NULL OR ended_at >= "at"),`,
		"  minute_at TIMESTAMPTZ NOT NULL CHECK (epoch_ms(minute_at) % 60000 = 0),",
		"  disputed BOOLEAN DEFAULT false NOT NULL,",
		"  ok BOOLEAN,",
		"  cost_usd DECIMAL(18, 9),",
		"  decision_ids VARCHAR[],",
		"  every INTERVAL,",
		"  state BLOB NOT NULL CHECK (octet_length(state) <= 262144),",
		"  fields JSON CHECK (length(fields) <= 8192),",
		`  "offset" BIGINT DEFAULT 0 NOT NULL CHECK ("offset" >= 0),`,
		`  "end" VARCHAR,`,
		"  from_day VARCHAR NOT NULL CHECK (from_day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),",
	} {
		if !strings.Contains(all, must) {
			t.Errorf("the registry's DuckDB DDL lacks %q", must)
		}
	}

	made := record.Table{Name: "zz_marks", Kind: record.Fact, PrimaryKey: []string{"id", "at"},
		Columns: []record.Column{
			{Name: "id", Type: record.Text, Check: "id <> 'at' AND id <> \"end\""},
			{Name: "at", Type: record.Time},
			{Name: "end", Type: record.Integer},
			{Name: "on", Type: record.Bool, Default: new("1")},
			{Name: "amount", Type: record.Decimal, Nullable: true},
			{Name: "ids", Type: record.TextList, Nullable: true},
			{Name: "body", Type: record.Blob, Check: "length(body) < 9 AND length( body ) > 0"},
			{Name: "n", Type: record.Real, Check: "n >= 0"},
			{Name: "doc", Type: record.JSON, Nullable: true},
		},
		Indexes: []record.Index{{Name: "zz_marks_end", Columns: []string{"end", "on"}, Unique: true}}}
	got, err := ddl.Render(ddl.DuckDB, []record.Table{made})
	if err != nil {
		t.Fatal(err)
	}
	want := `CREATE TABLE zz_marks (
  id VARCHAR NOT NULL CHECK (id <> 'at' AND id <> "end"),
  "at" TIMESTAMPTZ NOT NULL,
  "end" BIGINT NOT NULL,
  "on" BOOLEAN DEFAULT true NOT NULL,
  amount DECIMAL(18, 9),
  ids VARCHAR[],
  body BLOB NOT NULL CHECK (octet_length(body) < 9 AND octet_length(body ) > 0),
  n DOUBLE NOT NULL CHECK (n >= 0),
  doc JSON,
  PRIMARY KEY (id, "at")
);
CREATE UNIQUE INDEX zz_marks_end ON zz_marks ("end", "on");

`
	if got != want {
		t.Errorf("the made-up table renders\n%s\nwant\n%s", got, want)
	}

	for _, c := range []struct {
		col  record.Column
		want string
	}{
		{record.Column{Name: "b", Type: record.Bool, Default: new("2")}, "not 0 or 1"},
		{record.Column{Name: "w", Type: record.Time, Default: new("0")}, "has a DEFAULT"},
		{record.Column{Name: "l", Type: record.TextList, Default: new("'[]'")}, "has a DEFAULT"},
		{record.Column{Name: "u", Type: "uuid"}, `type "uuid"`},
	} {
		bad := record.Table{Name: "zz_bad", Kind: record.Fact, Columns: []record.Column{c.col}}
		if _, err := ddl.Render(ddl.DuckDB, []record.Table{bad}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("column %s: %v, want an error saying %q", c.col.Name, err, c.want)
		}
	}
	again, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil || again != all {
		t.Errorf("two renders differ: %v", err)
	}
}

// Each of References counts the rows of its table whose key names no row
// of the table it references, and only those: run on a store built from
// the SQLite DDL with its keys off, as a DuckDB store holds none, a row
// whose key names nothing is counted 1, the same row once its parent is
// written is counted 0, and a row whose optional key is NULL is not
// counted. The queries read the same in DuckDB.
//
// What it costs when this fails: a store with no keys keeps an orphan row
// unseen, and every join from it to its parent drops it; or the check
// counts a row whose parent is there, and every store looks broken.
func TestReferencesCountOrphans(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	src, err := ddl.Render(ddl.SQLite, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(0)")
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
	refs := ddl.References(record.Tables())
	keys := ddl.ForeignKeys(record.Tables())
	if len(refs) == 0 || len(refs) != len(keys) {
		t.Fatalf("%d references for %d keys", len(refs), len(keys))
	}
	optional := 0
	for i, r := range refs {
		k := keys[i]
		count := func(tx *sql.Tx, when string) {
			t.Helper()
			var n int
			if err := tx.QueryRowContext(ctx, r.Query).Scan(&n); err != nil {
				t.Fatalf("%s: %v\n%s", r.Name, err, r.Query)
			}
			if want := map[string]int{"orphan": 1, "parent": 0, "null": 0}[when]; n != want {
				t.Errorf("%s with its %s: counted %d, want %d", r.Name, when, n, want)
			}
		}
		insert := func(tx *sql.Tx, table string, set map[string]any) {
			t.Helper()
			cols, args := row(tables[table], set)
			q := "INSERT INTO \"" + table + "\" (" + strings.Join(cols, ", ") + ") VALUES (?" + strings.Repeat(", ?", len(cols)-1) + ")" //nolint:gosec // the schema's own names; the values are bound
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				t.Fatalf("%s: a %s row: %v", r.Name, table, err)
			}
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		child, parent := map[string]any{}, map[string]any{}
		nullable := true
		for j, c := range k.Columns {
			v := orphanValue(tables[k.Table], c)
			child[c], parent[k.RefColumns[j]] = v, v
			nullable = nullable && column(tables[k.Table], c).Nullable
		}
		if k.Table == k.Ref { // a self-reference: the child's own key must differ from its parent's
			for _, pk := range tables[k.Table].PrimaryKey {
				if _, set := child[pk]; !set {
					child[pk] = "child"
				}
			}
		}
		insert(tx, k.Table, child)
		count(tx, "orphan")
		insert(tx, k.Ref, parent)
		count(tx, "parent")
		_ = tx.Rollback()

		if nullable {
			optional++
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			insert(tx, k.Table, map[string]any{})
			count(tx, "null")
			_ = tx.Rollback()
		}
	}
	if optional == 0 {
		t.Error("no key is optional, so a NULL key was never tried")
	}
}

// orphanValue is a value of c of tb that no row row() writes holds: text
// that is not row's "x", and a time or an integer a minute past row's.
func orphanValue(tb record.Table, c string) any {
	switch column(tb, c).Type {
	case record.Integer, record.Time:
		return aMinute + 60000
	default:
		return "orphan"
	}
}

func column(tb record.Table, name string) record.Column {
	for _, c := range tb.Columns {
		if c.Name == name {
			return c
		}
	}
	return record.Column{}
}
