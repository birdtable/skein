// Package ddl renders the record schema's tables (schema/record) as one
// SQL dialect's DDL, so the tables are typed once and every store creates
// them from the same definition. The output is
// deterministic: the tables by name, each one's columns and indexes in the
// order its definition gives them, so two renders are the same bytes.
// Foreign keys come only from the relations data (fk.go), each checked
// at commit: DEFERRABLE INITIALLY DEFERRED.
package ddl

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/birdtable/skein/schema/record"
)

// The words more than one dialect writes.
const (
	sqlText    = "TEXT"
	sqlInteger = "INTEGER"
	sqlBigint  = "BIGINT"
	notNull    = " NOT NULL"
)

// createIndex is ix's CREATE INDEX on t, UNIQUE where it is, its columns
// as names writes them.
func createIndex(t record.Table, ix record.Index, names func([]string) string) string {
	unique := ""
	if ix.Unique {
		unique = "UNIQUE "
	}
	return "CREATE " + unique + "INDEX " + ix.Name + " ON " + t.Name + " (" + names(ix.Columns) + ");"
}

// A Dialect writes one SQL dialect's statements for a table.
type Dialect interface {
	// Table is t's CREATE TABLE statement, with those of fks that it
	// writes inside one, or what t holds that the dialect cannot write.
	Table(t record.Table, fks []ForeignKey) (string, error)
	// Index is ix's CREATE INDEX statement on t.
	Index(t record.Table, ix record.Index) string
	// Keys are the statements that add fks after every table is
	// created, for a dialect that writes none inside a CREATE TABLE.
	Keys(fks []ForeignKey) []string
}

// Render is every table of tables as d writes it: each CREATE TABLE, then
// its indexes, the tables in name order whatever order they come in, and
// last the keys d adds once every table is there. A key is written only
// where both its tables are given.
func Render(d Dialect, tables []record.Table) (string, error) {
	sorted := slices.Clone(tables)
	slices.SortFunc(sorted, func(a, b record.Table) int { return strings.Compare(a.Name, b.Name) })
	fks := ForeignKeys(sorted)
	var b strings.Builder
	for i, t := range sorted {
		if i > 0 && sorted[i-1].Name == t.Name {
			return "", fmt.Errorf("table %s is given twice", t.Name)
		}
		s, err := d.Table(t, keysOf(t.Name, fks))
		if err != nil {
			return "", err
		}
		b.WriteString(s)
		b.WriteString("\n")
		for _, ix := range t.Indexes {
			b.WriteString(d.Index(t, ix))
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if keys := d.Keys(fks); len(keys) > 0 {
		b.WriteString(strings.Join(keys, "\n"))
		b.WriteString("\n")
	}
	return b.String(), nil
}

// GoldenDir is where the golden files lie, from the repository's root: what
// task schema-ddl writes and TestGolden reads.
const GoldenDir = "schema/ddl/testdata"

// Goldens is every table of the record schema as each dialect writes it, by
// the golden file's name under GoldenDir: sqlite.sql, postgres.sql and
// duckdb.sql, and references.sql, the query of each relation DuckDB holds
// no key for (References). A column, a type, a key, an index or a CHECK
// list that changes is a diff of these files in review.
func Goldens() (map[string]string, error) {
	out := map[string]string{"references.sql": renderReferences(record.Tables())}
	for name, d := range map[string]Dialect{"sqlite.sql": SQLite, "postgres.sql": Postgres, "duckdb.sql": DuckDB} {
		s, err := Render(d, record.Tables())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = s
	}
	return out, nil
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
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var faults []string
	for _, name := range names {
		want, err := fs.ReadFile(fsys, name)
		switch {
		case err != nil:
			faults = append(faults, fmt.Sprintf("%s: %v (task schema-ddl writes it)", name, err))
		case files[name] != string(want):
			faults = append(faults, name+" is stale (task schema-ddl writes it again): "+firstDiff(files[name], string(want)))
		}
	}
	if len(faults) > 0 {
		return errors.New(strings.Join(faults, "\n"))
	}
	return nil
}

// firstDiff is the first line where rendered and golden part, numbered,
// or how many lines each has when one is the other's start.
func firstDiff(rendered, golden string) string {
	r, g := strings.Split(rendered, "\n"), strings.Split(golden, "\n")
	for i := 0; i < len(r) && i < len(g); i++ {
		if r[i] != g[i] {
			return fmt.Sprintf("line %d: rendered %q, golden %q", i+1, r[i], g[i])
		}
	}
	return fmt.Sprintf("the rendered DDL is %d lines and the golden %d", len(r), len(g))
}
