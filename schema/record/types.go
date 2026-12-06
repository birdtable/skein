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
)

// Type is a column's type, in words every dialect can map.
type Type string

// The column types.
const (
	Text    Type = "text"
	Integer Type = "integer"
	Real    Type = "real"
	Blob    Type = "blob"
	JSON    Type = "json"
)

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
	Columns    []Column
	PrimaryKey []string
	Indexes    []Index
	Note       string
}

// Check is what is wrong with t, nil when nothing is: a table needs a name,
// a known kind and columns, each named once with a known type, and its key
// and indexes name columns it has.
func (t Table) Check() error {
	var errs []error
	if t.Name == "" {
		errs = append(errs, errors.New("a table has no name"))
	}
	if !slices.Contains([]Kind{Fact, Rollup, Reference, Auxiliary}, t.Kind) {
		errs = append(errs, fmt.Errorf("table %s: kind %q is not fact, rollup, reference or auxiliary", t.Name, t.Kind))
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
		if !slices.Contains([]Type{Text, Integer, Real, Blob, JSON}, c.Type) {
			errs = append(errs, fmt.Errorf("table %s: column %s has type %q", t.Name, c.Name, c.Type))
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
