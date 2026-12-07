package index

import (
	"bufio"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	recordddl "github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// oracleDir holds each record table's columns as 12.2 lists them, one
// file per table (schema/record/testdata/columns/README.md).
var oracleDir = filepath.Join("..", "..", "schema", "record", "testdata", "columns")

// oracleColumn is one line of an oracle file: a column as SQLite's
// PRAGMA table_info says it, its type in SQLite's word.
type oracleColumn struct {
	typ     string
	notNull bool
	pk      int
}

// schema/ddl's SQLite DDL creates every table the record
// registers, in an in-memory SQLite on the store's own driver, and PRAGMA
// table_info lists each table's columns as its oracle file does: name,
// type (json is TEXT, sqliteWords), NOT NULL and place in the key. Every table is
// counted against the oracle files, not a fixed number. The test is here,
// not in schema/ddl, because the schema module requires nothing (ruling
// 57) and this package is the one that holds the driver.
//
// What it costs when this fails: the one schema renders DDL that SQLite
// refuses, or creates a table whose columns are not the ones the record
// says, and every store built from it starts wrong.
func TestSQLiteRendersEveryTable(t *testing.T) {
	tables := record.Tables()
	oracles := readOracles(t)
	if len(tables) == 0 || len(tables) != len(oracles) {
		t.Fatalf("the registry has %d tables and %s holds %d oracle files", len(tables), oracleDir, len(oracles))
	}
	src, err := recordddl.Render(recordddl.SQLite, tables)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // one connection, so one in-memory database
	if _, err := db.Exec(src); err != nil {
		t.Fatalf("SQLite refuses the rendered DDL: %v\n%s", err, src)
	}
	for _, tb := range tables {
		want, ok := oracles[tb.Name]
		if !ok {
			t.Errorf("table %s has no oracle file", tb.Name)
			continue
		}
		got := tableInfo(t, db, tb.Name)
		for name, w := range want {
			if g, ok := got[name]; !ok {
				t.Errorf("table %s: SQLite has no column %s", tb.Name, name)
			} else if g != w {
				t.Errorf("table %s: column %s is %+v in SQLite, %+v in its oracle", tb.Name, name, g, w)
			}
		}
		for name := range got {
			if _, ok := want[name]; !ok {
				t.Errorf("table %s: SQLite has column %s, which its oracle does not", tb.Name, name)
			}
		}
	}
}

// tableInfo is PRAGMA table_info of table, by column name.
func tableInfo(t *testing.T, db *sql.DB, table string) map[string]oracleColumn {
	t.Helper()
	rows, err := db.Query("SELECT name, type, \"notnull\", pk FROM pragma_table_info(?)", table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]oracleColumn{}
	for rows.Next() {
		var name string
		var c oracleColumn
		if err := rows.Scan(&name, &c.typ, &c.notNull, &c.pk); err != nil {
			t.Fatal(err)
		}
		out[name] = c
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Errorf("SQLite has no table %s", table)
	}
	return out
}

// sqliteWords are the record's types SQLite holds as another of its own:
// JSON and a list as TEXT, a time, a length of time and a bool as INTEGER, an amount as REAL.
//
//nolint:gochecknoglobals // the test's data, read only
var sqliteWords = map[string]string{"json": "TEXT", "text[]": "TEXT", "time": "INTEGER", "duration": "INTEGER", "bool": "INTEGER", "decimal": "REAL"}

// readOracles are the oracle files, by table, each column as SQLite
// names it.
func readOracles(t *testing.T) map[string]map[string]oracleColumn {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(oracleDir, "*.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]oracleColumn{}
	for _, p := range paths {
		f, err := os.Open(p) //nolint:gosec // the repo's own testdata
		if err != nil {
			t.Fatal(err)
		}
		cols := map[string]oracleColumn{}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			f := strings.Split(line, "\t")
			if len(f) != 4 {
				t.Fatalf("%s: %q is not four fields", p, line)
			}
			pk, err := strconv.Atoi(f[3])
			if err != nil {
				t.Fatalf("%s: %q: %v", p, line, err)
			}
			typ := strings.ToUpper(f[1])
			if word, ok := sqliteWords[f[1]]; ok {
				typ = word
			}
			cols[f[0]] = oracleColumn{typ: typ, notNull: f[2] == "no", pk: pk}
		}
		_ = f.Close()
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(p), ".tsv")] = cols
	}
	return out
}
