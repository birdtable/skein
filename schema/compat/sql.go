package compat

import (
	"fmt"
	"slices"
)

// SQL is every difference between two versions of the DDL d writes, each
// classed for a third party who reads the record through its tables and
// views (12.3, "the views are the contract"; #2762):
//
//   - breaking: a table, a column or a view removed; a column retyped,
//     made NOT NULL, given a CHECK or a collation, or computed otherwise;
//     a new column NOT NULL with no default; a key changed; a unique, check
//     or foreign key constraint added or changed; a table option added
//     (STRICT, WITHOUT ROWID); a unique index added or changed; and a
//     view's columns dropped or reordered;
//   - additive: a new table, view or index; a new column that may be NULL
//     or has a default; a column made nullable; a default added or
//     changed; a constraint, an option, a CHECK or an index dropped; a
//     column added at the end of a view's; and a view whose SELECT
//     changed, its columns the same.
//
// Both versions are read as a parsed model (sqlmodel.go), never as text, so
// spacing, line breaks, the case of a keyword and comments are no change. A
// table's columns are compared by name and a view's by position, since
// a view is read as the columns it returns, in order. A default dropped
// from a NOT NULL column breaks a writer that leaves the column out.
// Each change carries a pointer: /tables/ledger/columns/agent/type.
func SQL(d Dialect, old, next []byte) (Verdict, error) {
	o, err := readSQL(d, string(old))
	if err != nil {
		return Verdict{}, fmt.Errorf("the old DDL: %w", err)
	}
	n, err := readSQL(d, string(next))
	if err != nil {
		return Verdict{}, fmt.Errorf("the new DDL: %w", err)
	}
	w := &judge{}
	sqlTables(w, d, o, n)
	sqlIndexes(w, o.indexes, n.indexes)
	sqlViews(w, o.views, n.views)
	return Verdict{Changes: sorted(w.out)}, nil
}

func sqlTables(w *judge, d Dialect, o, n *sqlModel) {
	for _, name := range keysOf(o.tables, n.tables) {
		ot, oin := o.tables[name]
		nt, nin := n.tables[name]
		p := "/tables/" + escape(name)
		switch {
		case !nin:
			w.add(p, Breaking, "removed", columnNames(ot), nil)
		case !oin:
			w.add(p, Additive, "added", nil, columnNames(nt))
		default:
			judgeTable(w, d, p, ot, nt)
		}
	}
}

func judgeTable(w *judge, d Dialect, ptr string, o, n *sqlTable) {
	if !slices.Equal(o.key, n.key) {
		w.add(ptr+"/key", Breaking, "key changed", nilIfEmpty(o.key), nilIfEmpty(n.key))
	}
	sets(w, ptr+"/options", o.options, n.options, "option added", "option dropped")
	sets(w, ptr+"/constraints", o.constraints, n.constraints, "constraint added", "constraint dropped")
	for _, name := range union(byName(o.columns), byName(n.columns)) {
		oc, oin := column(o, name)
		nc, nin := column(n, name)
		p := ptr + "/columns/" + escape(name)
		switch {
		case !nin:
			w.add(p, Breaking, "removed", oc.typ, nil)
		case !oin && nc.notNull && !defaulted(d, n, nc):
			w.add(p, Breaking, "added, NOT NULL without a default", nil, nc.typ)
		case !oin:
			w.add(p, Additive, "added", nil, nc.typ)
		default:
			sqlColumnChange(w, d, p, n, oc, nc)
		}
	}
}

// sqlColumnChange compares a column both versions hold; nt is the new
// version's table.
func sqlColumnChange(w *judge, d Dialect, ptr string, nt *sqlTable, o, n sqlColumn) {
	if o.typ != n.typ {
		w.add(ptr+"/type", Breaking, "retyped", o.typ, n.typ)
	}
	switch {
	case !o.notNull && n.notNull:
		w.add(ptr+"/nullable", Breaking, "made NOT NULL", true, false)
	case o.notNull && !n.notNull:
		w.add(ptr+"/nullable", Additive, "made nullable", false, true)
	}
	switch {
	case o.dflt == n.dflt:
	case n.dflt == "" && n.notNull && !defaulted(d, nt, n):
		w.add(ptr+"/default", Breaking, "default dropped", o.dflt, nil)
	case n.dflt == "":
		w.add(ptr+"/default", Additive, "default dropped", o.dflt, nil)
	case o.dflt == "":
		w.add(ptr+"/default", Additive, "default added", nil, n.dflt)
	default:
		w.add(ptr+"/default", Additive, "default changed", o.dflt, n.dflt)
	}
	tighten(w, ptr+"/check", o.check, n.check)
	tighten(w, ptr+"/collate", o.collate, n.collate)
	if o.generated != n.generated {
		w.add(ptr+"/generated", Breaking, "computed otherwise", nilIfEmpty(o.generated), nilIfEmpty(n.generated))
	}
}

// tighten classes a column's constraint: added or changed breaks, dropped
// widens.
func tighten(w *judge, ptr, o, n string) {
	switch {
	case o == n:
	case n == "":
		w.add(ptr, Additive, "dropped", o, nil)
	case o == "":
		w.add(ptr, Breaking, "added", nil, n)
	default:
		w.add(ptr, Breaking, "changed", o, n)
	}
}

// sets classes a set of a table's: each member added breaks, each dropped
// widens.
func sets(w *judge, ptr string, o, n []string, added, dropped string) {
	for _, s := range o {
		if !slices.Contains(n, s) {
			w.add(ptr, Additive, dropped, s, nil)
		}
	}
	for _, s := range n {
		if !slices.Contains(o, s) {
			w.add(ptr, Breaking, added, nil, s)
		}
	}
}

// sqlInteger is SQLite's one type whose key of one column is the row's id.
const sqlInteger = "INTEGER"

// defaulted is whether a writer may leave c out of a row of t: it has a
// default, an identity or a generated value, or, in SQLite, it is the
// row's id, an INTEGER key of one column in a table that keeps one.
func defaulted(d Dialect, t *sqlTable, c sqlColumn) bool {
	return c.dflt != "" || c.generated != "" ||
		(d == SQLite && c.typ == sqlInteger && slices.Equal(t.key, []string{c.name}) && !slices.Contains(t.options, "without rowid"))
}

func sqlIndexes(w *judge, o, n map[string]sqlIndex) {
	for _, name := range keysOf(o, n) {
		oi, oin := o[name]
		ni, nin := n[name]
		p := "/indexes/" + escape(name)
		switch {
		case !nin:
			w.add(p, Additive, "dropped", oi.text(), nil)
		case !oin && ni.unique:
			w.add(p, Breaking, "unique index added", nil, ni.text())
		case !oin:
			w.add(p, Additive, "added", nil, ni.text())
		case oi.text() == ni.text():
		case ni.unique:
			w.add(p, Breaking, "unique index changed", oi.text(), ni.text())
		default:
			w.add(p, Additive, "changed", oi.text(), ni.text())
		}
	}
}

// text is the index as one line, for a change to show.
func (ix sqlIndex) text() string {
	s := ""
	if ix.unique {
		s = "unique "
	}
	s += "on " + ix.table + " ("
	for i, e := range ix.entries {
		if i > 0 {
			s += ", "
		}
		s += e
	}
	s += ")"
	if ix.rest != "" {
		s += " " + ix.rest
	}
	return s
}

// sqlViews compares the views: a view's columns are its contract, by
// position, so one dropped or moved breaks and one added at the end
// widens.
func sqlViews(w *judge, o, n map[string]sqlView) {
	for _, name := range keysOf(o, n) {
		ov, oin := o[name]
		nv, nin := n[name]
		p := "/views/" + escape(name)
		switch {
		case !nin:
			w.add(p, Breaking, "removed", ov.columns, nil)
		case !oin:
			w.add(p, Additive, "added", nil, nv.columns)
		default:
			judgeView(w, p, ov, nv)
		}
	}
}

func judgeView(w *judge, ptr string, o, n sqlView) {
	var kept []string
	for _, c := range o.columns {
		if slices.Contains(n.columns, c) {
			kept = append(kept, c)
		} else {
			w.add(ptr+"/columns/"+escape(c), Breaking, "removed", c, nil)
		}
	}
	// Each column kept must stand where it stood, or every reader by
	// position reads another; a new one only after the last old one.
	if len(kept) == len(o.columns) && !slices.Equal(n.columns[:len(kept)], kept) ||
		len(kept) < len(o.columns) && !slices.Equal(only(n.columns, kept), kept) {
		w.add(ptr+"/columns", Breaking, "reordered", o.columns, n.columns)
	}
	for _, c := range n.columns {
		if !slices.Contains(o.columns, c) {
			w.add(ptr+"/columns/"+escape(c), Additive, "added", nil, c)
		}
	}
	if slices.Equal(o.columns, n.columns) && o.body != n.body {
		w.add(ptr+"/select", Additive, "redefined", o.body, n.body)
	}
}

// only is the members of list that are in keep, in list's order.
func only(list, keep []string) []string {
	var out []string
	for _, s := range list {
		if slices.Contains(keep, s) {
			out = append(out, s)
		}
	}
	return out
}

// keysOf is every key of o and n, sorted.
func keysOf[V any](o, n map[string]V) []string {
	keys := make([]string, 0, len(o)+len(n))
	for k := range o {
		keys = append(keys, k)
	}
	for k := range n {
		if _, ok := o[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// byName is a table's columns as a set by name, for union.
func byName(cs []sqlColumn) map[string]any {
	m := make(map[string]any, len(cs))
	for _, c := range cs {
		m[c.name] = true
	}
	return m
}

func column(t *sqlTable, name string) (sqlColumn, bool) {
	i := slices.IndexFunc(t.columns, func(c sqlColumn) bool { return c.name == name })
	if i < 0 {
		return sqlColumn{}, false
	}
	return t.columns[i], true
}

func columnNames(t *sqlTable) []string {
	out := make([]string, len(t.columns))
	for i, c := range t.columns {
		out[i] = c.name
	}
	return out
}

// nilIfEmpty is v, or nil where it is empty, so a change shows none.
func nilIfEmpty[T string | []string](v T) any {
	if len(v) == 0 {
		return nil
	}
	return v
}
