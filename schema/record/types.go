// Package record declares the record schema's tables: their columns, keys
// and indexes, each table in a file of its own that adds it to the
// registry from init. It imports the standard library only.
package record

import (
	"errors"
	"fmt"
	"slices"
)

// Kind is what a table holds.
type Kind string

// The kinds of table.
const (
	Fact      Kind = "fact"      // what happened, written once and never changed
	Rollup    Kind = "rollup"    // a sum over facts, made again from them at will
	Reference Kind = "reference" // names and values the facts point at
	Auxiliary Kind = "auxiliary" // what the store keeps for itself: cursors, versions
	Live      Kind = "live"      // what is so now, written over as it changes
)

// Class is how long a table's rows are kept. Only detail ages out: the
// store's sweep deletes it at keep_days once its session's sums are in
// session_totals. A table that names none is a fact, so one no one
// classed is kept.
type Class string

// The classes of table.
const (
	ClassChain  Class = "chain"  // the ledger's chain: never aged out
	ClassFact   Class = ""       // the facts of a run, and the zero value: kept
	ClassDetail Class = "detail" // what a session did step by step: aged out at keep_days
)

// Classes are every class, in the order they are declared.
//
//nolint:gochecknoglobals // the schema's data, read only
var Classes = []Class{ClassChain, ClassFact, ClassDetail}

// Type is a column's type, in words every dialect can map. A dialect with
// no type of its own for a time, a length of time, a truth, an exact amount
// or a list writes the nearest it has: SQLite and PostgreSQL keep a time as
// integer Unix milliseconds, a length of time as integer milliseconds, a
// truth as 0 or 1, an amount as a real and a list as JSON text; DuckDB has
// each.
type Type string

// The column types.
const (
	Text    Type = "text"
	Integer Type = "integer"
	Real    Type = "real"
	Blob    Type = "blob"
	JSON    Type = "json" // free-form: a runtime's own detail, kept as it came
	Time    Type = "time" // a moment, to the millisecond
	// Duration is a length of time, to the millisecond.
	Duration Type = "duration"
	Bool     Type = "bool" // true or false; its CHECK is the dialect's, never the column's
	// Decimal is an exact amount of money, to the nanodollar.
	Decimal Type = "decimal"
	// TextList is a list of text values, each an id.
	TextList Type = "text[]"
)

// Types are every column type, in the order they are declared.
//
//nolint:gochecknoglobals // the schema's data, read only
var Types = []Type{Text, Integer, Real, Blob, JSON, Time, Duration, Bool, Decimal, TextList}

// A Column is one column of a table.
type Column struct {
	Name     string
	Type     Type
	Nullable bool
	// Default is the column's default as SQL text, nil for none.
	Default *string
	// Check is a CHECK constraint's expression, "" for none.
	Check string
	// Note says what the column holds, for a reader of the schema.
	Note string
	// Writer is the one domain that writes the column, in a table more than
	// one writes: once a column names its writer, each outside the key does.
	Writer string
}

// An Index is one index over a table's columns, in order.
type Index struct {
	Name    string
	Columns []string
	Unique  bool
}

// A Table is one table of the schema.
type Table struct {
	Name       string
	Kind       Kind
	Class      Class // how long the table's rows are kept
	Columns    []Column
	PrimaryKey []string
	Indexes    []Index
	Note       string
	// Machine puts a live table in the machine's database though its key
	// holds a fleet's name: its rows are of every fleet the machine hosts.
	Machine bool
}

// Check is what is wrong with t, nil when nothing is: a table needs a name,
// a known kind, a known class and columns, each named once with a known type, and its key
// and indexes name columns it has. A Bool column has no CHECK of its own:
// a dialect with no boolean writes the one it needs.
func (t Table) Check() error {
	var errs []error
	if t.Name == "" {
		errs = append(errs, errors.New("a table has no name"))
	}
	if !slices.Contains([]Kind{Fact, Rollup, Reference, Auxiliary, Live}, t.Kind) {
		errs = append(errs, fmt.Errorf("table %s: kind %q is not fact, rollup, reference, auxiliary or live", t.Name, t.Kind))
	}
	if !slices.Contains(Classes, t.Class) {
		errs = append(errs, fmt.Errorf("table %s: class %q is not chain, detail or unset (a fact)", t.Name, t.Class))
	}
	if len(t.Columns) == 0 {
		errs = append(errs, fmt.Errorf("table %s has no columns", t.Name))
	}
	has := map[string]bool{}
	for _, c := range t.Columns {
		if c.Name == "" || has[c.Name] {
			errs = append(errs, fmt.Errorf("table %s: column %q is unnamed or named twice", t.Name, c.Name))
		}
		has[c.Name] = true
		if !slices.Contains(Types, c.Type) {
			errs = append(errs, fmt.Errorf("table %s: column %s has type %q", t.Name, c.Name, c.Type))
		}
		if c.Type == Bool && c.Check != "" {
			errs = append(errs, fmt.Errorf("table %s: column %s is a bool with a CHECK, which its type holds", t.Name, c.Name))
		}
	}
	if slices.ContainsFunc(t.Columns, func(c Column) bool { return c.Writer != "" }) {
		for _, c := range t.Columns {
			if key := slices.Contains(t.PrimaryKey, c.Name); key == (c.Writer != "") {
				errs = append(errs, fmt.Errorf("table %s: column %s names writer %q: each column outside the key names one, and none in it", t.Name, c.Name, c.Writer))
			}
		}
	}
	for _, k := range t.PrimaryKey {
		if !has[k] {
			errs = append(errs, fmt.Errorf("table %s: its key names %s, which it has no column for", t.Name, k))
		}
	}
	for _, ix := range t.Indexes {
		if ix.Name == "" || len(ix.Columns) == 0 {
			errs = append(errs, fmt.Errorf("table %s: an index is unnamed or covers no column", t.Name))
		}
		for _, c := range ix.Columns {
			if !has[c] {
				errs = append(errs, fmt.Errorf("table %s: index %s names %s, which it has no column for", t.Name, ix.Name, c))
			}
		}
	}
	return errors.Join(errs...)
}
