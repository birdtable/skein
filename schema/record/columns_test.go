package record

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// An oracleColumn is one line of a table's oracle file: a column as 12.2
// lists it (testdata/columns/README.md).
type oracleColumn struct {
	Type     Type
	Nullable bool
	Key      int // its place in the primary key, from 1; 0 outside it
}

// oracle reads dir/<table>.tsv, by column name.
func oracle(dir, table string) (map[string]oracleColumn, error) {
	f, err := os.Open(filepath.Join(dir, table+".tsv")) //nolint:gosec // the test's own data
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := map[string]oracleColumn{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			return nil, fmt.Errorf("%s.tsv:%d: %d fields, want name, type, nullable and key", table, n, len(fields))
		}
		key, err := strconv.Atoi(fields[3])
		if err != nil || key < 0 {
			return nil, fmt.Errorf("%s.tsv:%d: key %q is not 0 or a place in the key", table, n, fields[3])
		}
		if fields[2] != "yes" && fields[2] != "no" {
			return nil, fmt.Errorf("%s.tsv:%d: nullable %q is not yes or no", table, n, fields[2])
		}
		if _, dup := out[fields[0]]; dup {
			return nil, fmt.Errorf("%s.tsv:%d: column %s is listed twice", table, n, fields[0])
		}
		out[fields[0]] = oracleColumn{Type: Type(fields[1]), Nullable: fields[2] == "yes", Key: key}
	}
	return out, sc.Err()
}

// columnsAgainst is what differs between each table and its oracle file in
// dir: a table with no file, a column in one and not the other, and a
// column whose type, nullability or key position differs. None is nil.
func columnsAgainst(tables []Table, dir string) []error {
	var errs []error
	for _, t := range tables {
		want, err := oracle(dir, t.Name)
		if errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("table %s has no oracle file %s.tsv", t.Name, t.Name))
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, c := range t.Columns {
			w, ok := want[c.Name]
			if !ok {
				errs = append(errs, fmt.Errorf("table %s: column %s is not in its oracle file", t.Name, c.Name))
				continue
			}
			delete(want, c.Name)
			if c.Type != w.Type {
				errs = append(errs, fmt.Errorf("table %s: column %s is %s, its oracle says %s", t.Name, c.Name, c.Type, w.Type))
			}
			if c.Nullable != w.Nullable {
				errs = append(errs, fmt.Errorf("table %s: column %s nullable is %v, its oracle says %v", t.Name, c.Name, c.Nullable, w.Nullable))
			}
			if key := slices.Index(t.PrimaryKey, c.Name) + 1; key != w.Key {
				errs = append(errs, fmt.Errorf("table %s: column %s is key place %d, its oracle says %d", t.Name, c.Name, key, w.Key))
			}
		}
		missing := make([]string, 0, len(want))
		for name := range want {
			missing = append(missing, name)
		}
		slices.Sort(missing)
		for _, name := range missing {
			errs = append(errs, fmt.Errorf("table %s: column %s of its oracle file is missing", t.Name, name))
		}
	}
	return errs
}

// Every registered table is created with its full column set (12.1
// principle 4): each is held to its own oracle file of 12.2's columns,
// copied by the ticket that adds the table, and a table with none fails.
// It passes over an empty registry; the table tickets fill it.
//
// What it costs when this fails: a table ships short of a column 12.2
// names, and a store built from the schema cannot hold the fact.
func TestColumns(t *testing.T) {
	for _, err := range columnsAgainst(Tables(), "testdata/columns") {
		t.Error(err)
	}
}

// harnessTables are the two made-up tables testdata/harness's files are
// the oracle of.
func harnessTables() []Table {
	return []Table{
		{Name: "a", Kind: Fact, PrimaryKey: []string{"id"}, Columns: []Column{
			{Name: "id", Type: Text}, {Name: "at", Type: Integer},
			{Name: "project", Type: Text, Nullable: true}, {Name: "body", Type: JSON, Nullable: true}}},
		{Name: "b", Kind: Fact, PrimaryKey: []string{"machine", "seq"}, Columns: []Column{
			{Name: "machine", Type: Text}, {Name: "seq", Type: Integer},
			{Name: "hash", Type: Blob}, {Name: "weight", Type: Real, Nullable: true}}},
	}
}

// The checker TestColumns runs passes over a test registry of two tables
// that match their oracle files, and fails, naming what differs, when a
// table has no file, a column is missing from either side, or a column's
// type, nullability or key position differs.
//
// What it costs when this fails: TestColumns passes over a table that
// does not match 12.2, and the oracle files hold nothing.
func TestColumnsHarness(t *testing.T) {
	const dir = "testdata/harness"
	for _, tb := range harnessTables() {
		if err := tb.Check(); err != nil {
			t.Fatal(err)
		}
	}
	if errs := columnsAgainst(harnessTables(), dir); len(errs) != 0 {
		t.Fatalf("the two tables that match their oracle files: %v", errs)
	}
	cases := []struct {
		name   string
		change func(ts []Table) []Table
		want   string
	}{
		{"no oracle file", func(ts []Table) []Table {
			return append(ts, Table{Name: "c", Kind: Fact, Columns: []Column{{Name: "id", Type: Text}}})
		}, "table c has no oracle file c.tsv"},
		{"a column missing", func(ts []Table) []Table {
			ts[0].Columns = ts[0].Columns[:3]
			return ts
		}, "table a: column body of its oracle file is missing"},
		{"a column not in the oracle", func(ts []Table) []Table {
			ts[1].Columns = append(ts[1].Columns, Column{Name: "tenant", Type: Text, Nullable: true})
			return ts
		}, "table b: column tenant is not in its oracle file"},
		{"type differs", func(ts []Table) []Table {
			ts[1].Columns[2].Type = Text
			return ts
		}, "table b: column hash is text, its oracle says blob"},
		{"nullability differs", func(ts []Table) []Table {
			ts[0].Columns[1].Nullable = true
			return ts
		}, "table a: column at nullable is true, its oracle says false"},
		{"key position differs", func(ts []Table) []Table {
			ts[1].PrimaryKey = []string{"seq", "machine"}
			return ts
		}, "table b: column machine is key place 2, its oracle says 1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			errs := columnsAgainst(c.change(harnessTables()), dir)
			if len(errs) == 0 {
				t.Fatalf("no difference found, want %q", c.want)
			}
			if !slices.ContainsFunc(errs, func(e error) bool { return e.Error() == c.want }) {
				t.Errorf("found %v, want %q among them", errs, c.want)
			}
		})
	}
}
