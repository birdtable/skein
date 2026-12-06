package record

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// erLine is one relation line of an erDiagram: two entities, the
// cardinality between them and the label, unquoted.
var erLine = regexp.MustCompile(`^\s+([A-Z_]+) (\S+) ([A-Z_]+) : (.+)$`)

// erRelations are testdata/er.mmd's relation lines, each as
// "LEFT CARD RIGHT : label", in the file's order.
func erRelations(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/er.mmd")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for l := range strings.SplitSeq(string(b), "\n") {
		if m := erLine.FindStringSubmatch(l); m != nil {
			out = append(out, relLine(m[1], m[2], m[3], strings.Trim(m[4], `"`)))
		}
	}
	if len(out) == 0 {
		t.Fatal("testdata/er.mmd holds no relation line")
	}
	return out
}

func relLine(left, card, right, label string) string {
	return left + " " + card + " " + right + " : " + label
}

// columnsOf is each registered table's columns by name.
func columnsOf() map[string]map[string]Column {
	out := map[string]map[string]Column{}
	for _, t := range Tables() {
		cols := map[string]Column{}
		for _, c := range t.Columns {
			cols[c.Name] = c
		}
		out[t.Name] = cols
	}
	return out
}

// TestRelations holds the relations to the ER diagram: every relation line
// of testdata/er.mmd is one relation in the data and none is more, each
// side names a registered table and its columns, the tables are the line's
// two entities, and a relation is optional exactly where a referring
// column may be NULL.
func TestRelations(t *testing.T) {
	t.Parallel()
	want := erRelations(t)
	var got []string
	for _, r := range Relations {
		got = append(got, relLine(r.Left, r.Card, r.Right, r.Label))
	}
	for _, l := range want {
		if n := countOf(got, l); n != 1 {
			t.Errorf("the ER diagram's %q is %d relations in the data, want 1", l, n)
		}
	}
	for _, l := range got {
		if !slices.Contains(want, l) {
			t.Errorf("the data's relation %q is not a line of the ER diagram", l)
		}
	}
	cols := columnsOf()
	for _, r := range Relations {
		name := relLine(r.Left, r.Card, r.Right, r.Label)
		for _, f := range relationFaults(r, cols) {
			t.Errorf("%s: %s", name, f)
		}
	}
}

// relationFaults is what is wrong with r against the registry.
func relationFaults(r Relation, cols map[string]map[string]Column) []string {
	var out []string
	left, lok := Entities[r.Left]
	right, rok := Entities[r.Right]
	if !lok || !rok {
		return []string{"an entity is not in Entities"}
	}
	ends := []string{r.From.Table, r.To.Table}
	slices.Sort(ends)
	tabs := []string{left, right}
	slices.Sort(tabs)
	if !slices.Equal(ends, tabs) {
		out = append(out, fmt.Sprintf("its tables are %v, the line's entities are %v", ends, tabs))
	}
	if len(r.From.Columns) == 0 || len(r.From.Columns) != len(r.To.Columns) {
		out = append(out, fmt.Sprintf("from %v and to %v do not pair up", r.From.Columns, r.To.Columns))
	}
	nullable := false
	for _, key := range []Key{r.From, r.To} {
		tc, ok := cols[key.Table]
		if !ok {
			out = append(out, "no registered table "+key.Table)
			continue
		}
		for _, c := range key.Columns {
			if _, ok := tc[c]; !ok {
				out = append(out, fmt.Sprintf("no column %s.%s", key.Table, c))
			}
		}
	}
	for _, c := range r.From.Columns {
		if col, ok := cols[r.From.Table][c]; ok && col.Nullable {
			nullable = true
		}
	}
	if r.Optional != nullable {
		out = append(out, fmt.Sprintf("Optional is %v, but whether a referring column may be NULL is %v", r.Optional, nullable))
	}
	return out
}

func countOf(xs []string, x string) int {
	n := 0
	for _, y := range xs {
		if y == x {
			n++
		}
	}
	return n
}

// diagramKeys are the primary keys the ER diagram marks PK.
//
//nolint:gochecknoglobals // the test's table
var diagramKeys = map[string][]string{
	"config_versions": {"id"},
	"runs":            {"id"},
	"steps":           {"id"},
	"artifacts":       {"id"},
	"proofs":          {"id"},
	"decisions":       {"id"},
	"cost_lines":      {"step_id", "cause_kind", "cause_ref"},
	"events":          {"source_id", "at_offset"},
	"ledger":          {"machine", "seq"},
	"claims":          {"entity_kind", "entity_id", "field", "source_id", "at_offset"},
}

// TestPrimaryKeys holds every table's primary key: the data names each
// registered table once, its key is the one the table registers, every
// column of it is the table's, and the keys the ER diagram marks are as
// it marks them.
func TestPrimaryKeys(t *testing.T) {
	t.Parallel()
	cols := columnsOf()
	for _, tb := range Tables() {
		key, ok := PrimaryKeys[tb.Name]
		if !ok {
			t.Errorf("table %s has no primary key in PrimaryKeys", tb.Name)
			continue
		}
		if !slices.Equal(key, tb.PrimaryKey) {
			t.Errorf("%s's primary key is %v in PrimaryKeys, %v in its table", tb.Name, key, tb.PrimaryKey)
		}
		for _, c := range key {
			if _, ok := cols[tb.Name][c]; !ok {
				t.Errorf("%s's primary key names %s, which is not its column", tb.Name, c)
			}
		}
	}
	for name := range PrimaryKeys {
		if _, ok := cols[name]; !ok {
			t.Errorf("PrimaryKeys names %s, which is not a registered table", name)
		}
	}
	for name, want := range diagramKeys {
		if got := PrimaryKeys[name]; !slices.Equal(got, want) {
			t.Errorf("%s's primary key is %v, the ER diagram marks %v", name, got, want)
		}
	}
}
