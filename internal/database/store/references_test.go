//go:build cgo

package store

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// Each of References counts the rows of its table whose key names no row
// of the table it references, and only those, in DuckDB, which holds no
// key: for every relation, a row whose key names nothing is counted 1, the
// same row once its parent is written is counted 0, and a row whose
// optional key is NULL is not counted.
//
// What it costs when this fails: a store with no keys keeps an orphan row
// unseen, and every join from it to its parent drops it; or the check
// counts a row whose parent is there, and every store looks broken.
func TestEveryReferenceCountsItsOrphansInDuckDB(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := recordDB(t)
	tables := map[string]record.Table{}
	for _, tb := range record.Tables() {
		tables[tb.Name] = tb
	}
	refs, err := ddl.References(record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	keys := ddl.ForeignKeys(record.Tables())
	if len(refs) == 0 || len(refs) != len(keys) {
		t.Fatalf("%d references for %d keys", len(refs), len(keys))
	}
	byName := map[string]ddl.Reference{}
	for _, r := range refs {
		byName[r.Name] = r
	}
	optional := 0
	for _, k := range keys {
		r, ok := byName[k.Table+"("+strings.Join(k.Columns, ", ")+") -> "+k.Ref+"("+strings.Join(k.RefColumns, ", ")+")"]
		if !ok {
			t.Errorf("no reference for the key of %s(%v) -> %s(%v)", k.Table, k.Columns, k.Ref, k.RefColumns)
			continue
		}
		count := func(tx *sql.Tx, when string) {
			t.Helper()
			var n int
			if err := tx.QueryRowContext(ctx, r.Query).Scan(&n); err != nil {
				t.Fatalf("%s: %v\n%s", r.Name, err, r.Query)
			}
			if want := map[string]int{"orphan": 1, "parent": 0, "null": 0}[when]; n != want {
				t.Errorf("%s with its %s: counted %d, want %d", r.Name, when, n, want)
			}
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		child, parent := map[string]any{}, map[string]any{}
		nullable := true
		for j, c := range k.Columns {
			v := orphanValue(tables[k.Table], c)
			child[c], parent[k.RefColumns[j]] = v, v
			nullable = nullable && columnOf(tables[k.Table], c).Nullable
		}
		if k.Table == k.Ref { // a self-reference: the child's own key must differ from its parent's
			for _, pk := range tables[k.Table].PrimaryKey {
				if _, set := child[pk]; !set {
					child[pk] = "child"
				}
			}
		}
		insertRow(ctx, t, tx, tables[k.Table], child)
		count(tx, "orphan")
		insertRow(ctx, t, tx, tables[k.Ref], parent)
		count(tx, "parent")
		_ = tx.Rollback()

		if nullable {
			optional++
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			insertRow(ctx, t, tx, tables[k.Table], map[string]any{})
			count(tx, "null")
			_ = tx.Rollback()
		}
	}
	if optional == 0 {
		t.Error("no key is optional, so a NULL key was never tried")
	}
}

// DuckDB holds no key, so the order a feeder writes in never refuses a
// row: a step put before its session, its session before its source and
// the source before its machine, all in one transaction, commits, and the
// references count no orphan after. A step whose session never comes
// commits too, and the reference from steps to sessions counts it, alone.
//
// What it costs when this fails: a batch in the order a transcript gives
// fails, or a step names a session no row holds, and every join from the
// step to its session drops it unseen.
func TestAChildBeforeItsParentCommitsAndAnOrphanIsCounted(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := recordDB(t)
	refs, err := ddl.References(record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	tables := map[string]record.Table{}
	for _, tb := range record.Tables() {
		tables[tb.Name] = tb
	}
	put := func(rows ...struct {
		table string
		set   map[string]any
	}) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			insertRow(ctx, t, tx, tables[r.table], r.set)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("the rows' commit: %v", err)
		}
	}
	type row = struct {
		table string
		set   map[string]any
	}
	put(row{"steps", map[string]any{"id": "p-1", "session_id": "s-1", "source_id": 1}},
		row{"sessions", map[string]any{"id": "s-1", "kind": "main", "source_id": 1}},
		row{"sources", map[string]any{"id": 1, "machine": "box"}},
		row{"machines", map[string]any{"machine": "box"}})
	stepsToSessions := "steps(session_id) -> sessions(id)"
	counted := func() map[string]int {
		out := map[string]int{}
		for _, r := range refs {
			var n int
			if err := db.QueryRowContext(ctx, r.Query).Scan(&n); err != nil {
				t.Fatalf("%s: %v", r.Name, err)
			}
			if n != 0 {
				out[r.Name] = n
			}
		}
		return out
	}
	if got := counted(); len(got) != 0 {
		t.Errorf("children put before their parents, the parents in the same transaction, count orphans: %v", got)
	}
	put(row{"steps", map[string]any{"id": "p-2", "session_id": "s-none", "source_id": 1}})
	if got := counted(); len(got) != 1 || got[stepsToSessions] != 1 {
		t.Errorf("a step with no session counts %v, want %s alone at 1", got, stepsToSessions)
	}
}

// firstAllowed is the first word of a CHECK's IN list.
var firstAllowed = regexp.MustCompile(`IN \('([^']*)'`)

// aMinute is a minute's start, 14 November 2023 22:13 UTC, in milliseconds.
const aMinute int64 = 1699999980000

// insertRow puts a row of tb in tx: set's values, and a value of its type
// for every other column that may not be NULL and has no DEFAULT, as
// DuckDB holds it: text the first word its CHECK's list allows, or else x;
// an integer a minute's start in milliseconds and a time that minute,
// which every CHECK on a time takes; a minute; false; an empty list.
func insertRow(ctx context.Context, t *testing.T, tx *sql.Tx, tb record.Table, set map[string]any) {
	t.Helper()
	q, args := rowInsert(tb, set)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		t.Fatalf("a %s row: %v", tb.Name, err)
	}
}

// checked are the values a table's row takes where insertRow's own would
// break one of its CHECKs: a digest's 64 hex digits, a day as its date, and
// an anchor's reason where it has no receipt.
var checked = map[string]map[string]any{ //nolint:gochecknoglobals // a fixed table the tests read
	"content": {"digest": strings.Repeat("0", 64)},
	"anchors": {"reason": "offline"},
	"prices":  {"from_day": "2026-12-07"},
	// a size row holds a size or the reason it is unread, never neither
	"database_sizes": {"bytes": int64(0)},
	// a roster is a full path
	"engine_fleets": {"roster": "/acme/skein.toml"},
	"projects":      {"roster": "/acme/skein.toml"},
	// a row is the machine's database's or a fleet's
	"upkeep_settings": {"database": "machine"},
}

// rowInsert is insertRow's statement and its values.
func rowInsert(tb record.Table, set map[string]any) (string, []any) {
	var cols, marks []string
	var args []any
	for _, c := range tb.Columns {
		v, ok := set[c.Name]
		if !ok {
			v, ok = checked[tb.Name][c.Name]
		}
		if !ok && (c.Nullable || c.Default != nil) {
			continue
		}
		if !ok {
			v = map[record.Type]any{record.Text: "x", record.JSON: "{}", record.Integer: aMinute, record.Time: time.UnixMilli(aMinute),
				record.Duration: duckdb.Interval{Micros: time.Minute.Microseconds()}, record.Real: 0.0, record.Decimal: "0",
				record.Blob: []byte{0}, record.Bool: false, record.TextList: "[]"}[c.Type]
		}
		if m := firstAllowed.FindStringSubmatch(c.Check); !ok && m != nil && c.Type == record.Text {
			v = m[1]
		}
		if c.Type == record.Time {
			if n, isInt := v.(int64); isInt {
				v = time.UnixMilli(n)
			}
		}
		mark := "?"
		if c.Type == record.TextList {
			mark = "CAST(? AS VARCHAR[])"
		}
		cols, marks, args = append(cols, `"`+c.Name+`"`), append(marks, mark), append(args, v)
	}
	q := `INSERT INTO "` + tb.Name + `" (` + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
	return q, args
}

// orphanValue is a value of c of tb that no row insertRow writes holds:
// text that is not its "x", and a time or an integer a minute past its.
func orphanValue(tb record.Table, c string) any {
	switch columnOf(tb, c).Type {
	case record.Integer:
		return aMinute + 60000
	case record.Time:
		return time.UnixMilli(aMinute + 60000)
	default:
		return "orphan"
	}
}

// columnOf is tb's column name.
func columnOf(tb record.Table, name string) record.Column {
	for _, c := range tb.Columns {
		if c.Name == name {
			return c
		}
	}
	return record.Column{}
}
