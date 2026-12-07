package ddl_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// expectedFile holds the five chosen tables as PostgreSQL's DDL, exactly.
const expectedFile = "testdata/postgres-expected.sql"

// chosen are the five tables the expected text holds, each for what it
// shows: sources a surrogate key, BYTEA and a reserved column name; prices
// a GLOB made a regular expression and DOUBLE PRECISION; sessions a
// reserved name and JSON as TEXT; claims a five-column key; ledger BYTEA
// and a DEFAULT beside a CHECK.
var chosen = []string{"sources", "prices", "sessions", "claims", "ledger"}

func tablesNamed(t *testing.T, names []string) []record.Table {
	t.Helper()
	var out []record.Table
	for _, tb := range record.Tables() {
		if slices.Contains(names, tb.Name) {
			out = append(out, tb)
		}
	}
	if len(out) != len(names) {
		t.Fatalf("the registry holds %d of the tables %v", len(out), names)
	}
	return out
}

// Render(Postgres, ...) is the expected text for the five chosen tables,
// and over the whole registry writes no SQLite word: no STRICT, no WITHOUT
// ROWID, no GLOB. An index renders as SQLite's does, its reserved column
// quoted.
//
// What it costs when this fails: the shared store's schema drifts from
// the embedded one's, or carries a word PostgreSQL refuses, and the
// differential run fails on the first statement.
func TestPostgresRenders(t *testing.T) {
	got, err := ddl.Render(ddl.Postgres, tablesNamed(t, chosen))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(expectedFile, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("%s: %v (SKEIN_GOLDEN=write writes it)", expectedFile, err)
	}
	if got != string(want) {
		t.Errorf("the five tables render otherwise than %s:\n--- got\n%s\n--- want\n%s", expectedFile, got, want)
	}
	all, err := ddl.Render(ddl.Postgres, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{`STRICT`, `WITHOUT\s+ROWID`, `GLOB`, `BLOB`, `AUTOINCREMENT`} {
		if regexp.MustCompile(`(?i)\b` + word + `\b`).MatchString(all) {
			t.Errorf("the registry's PostgreSQL DDL holds the SQLite word %s", word)
		}
	}
	for _, must := range []string{"id BIGINT GENERATED ALWAYS AS IDENTITY NOT NULL", "head_sum BYTEA", `"offset" BIGINT`, `"end" TEXT`,
		"per_mtok_in DOUBLE PRECISION", `from_day ~ '^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$'`} {
		if !strings.Contains(all, must) {
			t.Errorf("the registry's PostgreSQL DDL lacks %q", must)
		}
	}
	ix := record.Table{Name: "zz_marks", Kind: record.Fact, PrimaryKey: []string{"id"},
		Columns: []record.Column{{Name: "id", Type: record.Text}, {Name: "end", Type: record.Integer}},
		Indexes: []record.Index{{Name: "zz_marks_end", Columns: []string{"end"}, Unique: true}}}
	if s, err := ddl.Render(ddl.Postgres, []record.Table{ix}); err != nil || !strings.Contains(s, `CREATE UNIQUE INDEX zz_marks_end ON zz_marks ("end");`) {
		t.Errorf("an index on a reserved column: %v\n%s", err, s)
	}
	again, err := ddl.Render(ddl.Postgres, record.Tables())
	if err != nil || again != all {
		t.Errorf("two renders differ: %v", err)
	}
}

// A table as one dialect's DDL text holds it: its columns and its key.
type shape struct{ columns, key []string }

var (
	createTable = regexp.MustCompile(`(?m)^CREATE TABLE (\S+) \($`)
	keyLine     = regexp.MustCompile(`^  PRIMARY KEY \((.*)\)$`)
)

// shapes reads back what a dialect wrote: each table's column names and
// key columns, quotes taken off, from the text alone. A foreign key's line
// is neither (TestEveryRelationIsAForeignKey holds the keys).
func shapes(t *testing.T, sql string) map[string]shape {
	t.Helper()
	out := map[string]shape{}
	for _, block := range strings.Split(sql, "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		for len(lines) > 1 && strings.HasPrefix(lines[0], "CREATE SEQUENCE ") { // DuckDB's surrogate key
			lines = lines[1:]
		}
		m := createTable.FindStringSubmatch(lines[0])
		if m == nil {
			continue
		}
		var s shape
		for _, l := range lines[1:] {
			if strings.HasPrefix(l, ")") {
				break
			}
			if strings.HasPrefix(l, "  FOREIGN KEY ") {
				continue
			}
			if k := keyLine.FindStringSubmatch(strings.TrimSuffix(l, ",")); k != nil {
				for _, c := range strings.Split(k[1], ", ") {
					s.key = append(s.key, strings.Trim(c, `"`))
				}
				continue
			}
			s.columns = append(s.columns, strings.Trim(strings.Fields(l)[0], `"`))
		}
		out[m[1]] = s
	}
	return out
}

// Every dialect renders the same tables, the same columns in the same
// order and the same keys, read back from the text each writes: the
// stores hold the same data (13.3).
//
// What it costs when this fails: a column one store keeps and another
// drops, and a row copied between them loses it.
func TestDialectsAgree(t *testing.T) {
	lite, err := ddl.Render(ddl.SQLite, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	a := shapes(t, lite)
	if len(a) != len(record.Tables()) {
		t.Fatalf("SQLite renders %d tables of %d", len(a), len(record.Tables()))
	}
	for _, d := range []struct {
		name    string
		dialect ddl.Dialect
	}{{"PostgreSQL", ddl.Postgres}, {"DuckDB", ddl.DuckDB}} {
		src, err := ddl.Render(d.dialect, record.Tables())
		if err != nil {
			t.Fatal(err)
		}
		b := shapes(t, src)
		if len(b) != len(a) {
			t.Errorf("SQLite renders %d tables and %s %d", len(a), d.name, len(b))
		}
		for name, s := range a {
			o, ok := b[name]
			switch {
			case !ok:
				t.Errorf("%s renders no table %s", d.name, name)
			case !slices.Equal(s.columns, o.columns):
				t.Errorf("%s: SQLite's columns %v, %s's %v", name, s.columns, d.name, o.columns)
			case !slices.Equal(s.key, o.key):
				t.Errorf("%s: SQLite's key %v, %s's %v", name, s.key, d.name, o.key)
			}
		}
	}
}
