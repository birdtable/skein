// Package ddl renders the record schema's tables (schema/record) through
// go-sql's ddl, so the tables are typed once and every store creates them
// from the same definition: PostgreSQL and DuckDB. This package
// says what go-sql cannot know of skein's schema: which relations are keys
// (fk.go), which integer key the database numbers, and how DuckDB reads a
// time in a CHECK that holds a number.
package ddl

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	goddl "github.com/birdtable/go-sql/ddl"

	"github.com/birdtable/skein/schema/record"
)

// A Dialect is one database's DDL, as go-sql writes it.
type Dialect = goddl.Dialect

// The dialects.
//
//nolint:gochecknoglobals // go-sql's dialects, named here for skein's callers
var (
	Postgres = goddl.Postgres
	DuckDB   = goddl.DuckDB
)

// Tables are tables as go-sql reads them: each column's type, default and
// CHECK as the record gives them, the single integer key named id numbered
// by the database, DuckDB's CHECK where it reads a time as a number, and
// the keys of the relations both of whose tables are given.
func Tables(tables []record.Table) []goddl.Table {
	keys := ForeignKeys(tables)
	out := make([]goddl.Table, 0, len(tables))
	for _, t := range tables {
		g := goddl.Table{Name: t.Name, PrimaryKey: t.PrimaryKey}
		for _, c := range t.Columns {
			g.Columns = append(g.Columns, column(t, c))
		}
		for _, ix := range t.Indexes {
			g.Indexes = append(g.Indexes, goddl.Index{Name: ix.Name, Columns: ix.Columns, Unique: ix.Unique})
		}
		for _, k := range keys {
			if k.Table == t.Name {
				g.ForeignKeys = append(g.ForeignKeys, goddl.ForeignKey{Columns: k.Columns, Ref: k.Ref, RefColumns: k.RefColumns})
			}
		}
		out = append(out, g)
	}
	return out
}

// column is c of t as go-sql reads it.
func column(t record.Table, c record.Column) goddl.Column {
	g := goddl.Column{Name: c.Name, Type: goddl.Type(c.Type), Nullable: c.Nullable, Default: c.Default, Check: c.Check,
		Identity: len(t.PrimaryKey) == 1 && t.PrimaryKey[0] == c.Name && c.Name == "id" && c.Type == record.Integer}
	if duck := duckCheck(t, c.Check); duck != c.Check {
		g.CheckIn = map[goddl.Dialect]string{goddl.DuckDB: duck}
	}
	return g
}

// number finds a number in a CHECK, and literal a quoted string or name,
// which says none.
var (
	number  = regexp.MustCompile(`\b[0-9]+\b`)
	literal = regexp.MustCompile(`'(?:[^']|'')*'|"[^"]*"`)
	word    = regexp.MustCompile(`\b[a-z_][a-z0-9_]*\b`)
)

// duckCheck is check, a CHECK on a column of t, as DuckDB reads it, where
// a time is a TIMESTAMPTZ and PostgreSQL holds its milliseconds:
// in a CHECK that compares with a number, each time column of t is its
// epoch_ms, so the bound that says a time is milliseconds and a minute's
// start still hold. A CHECK that compares two times is as written, and so
// are literals.
func duckCheck(t record.Table, check string) string {
	if !number.MatchString(literal.ReplaceAllString(check, "")) {
		return check
	}
	times := map[string]bool{}
	for _, c := range t.Columns {
		if c.Type == record.Time {
			times[c.Name] = true
		}
	}
	var b strings.Builder
	last := 0
	for _, lit := range append(literal.FindAllStringIndex(check, -1), []int{len(check), len(check)}) {
		b.WriteString(word.ReplaceAllStringFunc(check[last:lit[0]], func(w string) string {
			if times[w] {
				return "epoch_ms(" + w + ")"
			}
			return w
		}))
		b.WriteString(check[lit[0]:lit[1]])
		last = lit[1]
	}
	return b.String()
}

// Render is every table of tables as d writes it, one statement a line, in
// go-sql's order: by table name, and last the keys d adds once every table
// is there. A key is written only where both its tables are given.
func Render(d Dialect, tables []record.Table) (string, error) {
	statements, err := goddl.Render(d, Tables(tables))
	if err != nil {
		return "", err
	}
	return strings.Join(statements, "\n") + "\n", nil
}

// RenderJSON is sql with each JSON helper written as d reads it (go-sql's
// ddl.RenderJSON).
func RenderJSON(d Dialect, sql string) (string, error) { return goddl.RenderJSON(d, sql) }

// A Reference is one foreign key as a query that counts the rows with no
// parent, named as Unenforced names a relation.
type Reference = goddl.Reference

// References are the keys of tables as queries, which a store that holds no
// key, DuckDB, runs to check its rows. Tables Render refuses, it refuses with
// the same error.
func References(tables []record.Table) ([]Reference, error) {
	return goddl.References(Tables(tables))
}

// GoldenDir is where the golden files lie, from the repository's root: what
// task schema-ddl writes and TestGolden reads.
const GoldenDir = "schema/ddl/testdata"

// Goldens is every table of the record schema as each dialect writes it, by
// the golden file's name under GoldenDir: postgres.sql and duckdb.sql, and
// references.sql, the query of each relation DuckDB holds no key for
// (References). go-sql renders SQLite's too, which no store of skein's
// creates, so it is left out. A column, a type, a key, an index or a CHECK
// list that changes is a diff of these files in review.
func Goldens() (map[string]string, error) {
	files, err := goddl.Goldens(Tables(record.Tables()))
	if err != nil {
		return nil, err
	}
	delete(files, "sqlite.sql")
	return files, nil
}

// Check compares Goldens with the files of fsys, by name at its root, and
// writes nothing: nil when each is the same bytes, or an error naming each
// file that is missing or stale, with the first line where it parts from
// what the code renders. The generator hands it os.DirFS(GoldenDir).
func Check(fsys fs.FS) error {
	files, err := Goldens()
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(files)) {
		got, err := fs.ReadFile(fsys, name)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("ddl: golden %s: %w", name, err))
		case files[name] != string(got):
			errs = append(errs, fmt.Errorf("ddl: golden %s is stale: %s", name, firstDiff(files[name], string(got))))
		}
	}
	return errors.Join(errs...)
}

// firstDiff is the first line where rendered and golden part, or how many
// lines each has when one is the other's start.
func firstDiff(rendered, golden string) string {
	r, g := strings.Split(rendered, "\n"), strings.Split(golden, "\n")
	for i := 0; i < len(r) && i < len(g); i++ {
		if r[i] != g[i] {
			return fmt.Sprintf("line %d: rendered %q, golden %q", i+1, r[i], g[i])
		}
	}
	return fmt.Sprintf("the rendered file is %d lines and the golden %d", len(r), len(g))
}
