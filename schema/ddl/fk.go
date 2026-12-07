package ddl

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/schema/record"
)

// A ForeignKey is one relation as the store holds it: Columns of Table
// reference Ref's RefColumns, checked when the transaction commits, so
// rows may come in any order inside one. A required relation's columns
// are NOT NULL already; an optional one's may be NULL, which no key
// checks (12.6, 13.3).
type ForeignKey struct {
	Table      string
	Columns    []string
	Ref        string
	RefColumns []string
}

// deferred is how every key is checked: at commit, never per statement.
const deferred = "DEFERRABLE INITIALLY DEFERRED"

// Unenforced are the relations no foreign key can hold, each with why,
// by relationName. A key needs a target that is a key of its table and
// values that are equal; each of these is a join the reader makes.
//
//nolint:gochecknoglobals // the schema's data, read only
var Unenforced = map[string]string{
	"runs(work_item) -> work_items(external_id)":      "an item's key is its pattern and external_id; external_id alone is not unique",
	"queue(work_item) -> work_items(external_id)":     "an item's key is its pattern and external_id; external_id alone is not unique",
	"links(entity_id) -> work_items(external_id)":     "entity_kind says which table entity_id names",
	"links(entity_id) -> artifacts(id)":               "entity_kind says which table entity_id names",
	"decisions(bound_to) -> artifacts(digest)":        "an approval is bound to a digest, which is not a key, and voided when it changes",
	"ledger(prev_hash) -> ledger(hash)":               "hash is not a key and is NULL before schema 2",
	"api_calls(model, at) -> prices(model, from_day)": "the price is the latest on or before the call's day: a range, not equality",
}

// relationName is r as Unenforced names it.
func relationName(r record.Relation) string {
	return r.From.Table + "(" + strings.Join(r.From.Columns, ", ") + ") -> " +
		r.To.Table + "(" + strings.Join(r.To.Columns, ", ") + ")"
}

// ForeignKeys are the keys of tables from the relations data, in the
// relations' order: every relation whose two tables are both given, but
// the ones Unenforced names.
func ForeignKeys(tables []record.Table) []ForeignKey {
	given := map[string]bool{}
	for _, t := range tables {
		given[t.Name] = true
	}
	var out []ForeignKey
	for _, r := range record.Relations {
		if _, skip := Unenforced[relationName(r)]; skip || !given[r.From.Table] || !given[r.To.Table] {
			continue
		}
		out = append(out, ForeignKey{Table: r.From.Table, Columns: r.From.Columns, Ref: r.To.Table, RefColumns: r.To.Columns})
	}
	return out
}

// keysOf are the keys of fks whose table is t.
func keysOf(t string, fks []ForeignKey) []ForeignKey {
	return slices.DeleteFunc(slices.Clone(fks), func(k ForeignKey) bool { return k.Table != t })
}
