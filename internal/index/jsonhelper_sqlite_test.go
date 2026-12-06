package index

import (
	"database/sql"
	"testing"

	recordddl "github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// A view that reads JSON keys through schema/ddl's helpers runs in SQLite on
// the store's own driver and reads a fixture row as the helpers say: the
// text of a string key, an integer that compares as an integer, a boolean
// as 1 or 0, and NULL for a key that is missing. The view's own text is in
// the subset. The test is here, not in schema/ddl, because the schema
// module requires nothing (ruling 57) and this package holds the driver.
//
// What it costs when this fails: a helper renders SQL that SQLite refuses,
// or a jsonint that is text, so a cache count compares as a string and a
// view's filter drops the rows it should keep.
func TestJSONHelpersReadAFixtureRowInSQLite(t *testing.T) {
	t.Parallel()
	view := `SELECT id, {json:native:service_tier} AS tier, {jsonint:native:cache_5m} AS c5, ` +
		`{jsonbool:native:async} AS async FROM zz_calls WHERE {jsonint:native:cache_5m} < 100 OR native NOT LIKE '%cache_5m%'`
	if err := record.Lint("view zz_cache", view); err != nil {
		t.Fatalf("the view's own text is outside the subset: %v", err)
	}
	rendered, err := recordddl.RenderJSON(recordddl.SQLite, view)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // one connection, so one in-memory database
	for _, s := range []string{
		`CREATE TABLE zz_calls (id TEXT NOT NULL PRIMARY KEY, native TEXT) STRICT`,
		`INSERT INTO zz_calls VALUES ('a', '{"service_tier":"priority","cache_5m":12,"async":true}'), ` +
			`('b', '{"service_tier":"standard","cache_5m":500,"async":false}'), ('c', '{"async":"true"}')`,
		`CREATE VIEW zz_cache AS ` + rendered,
	} {
		if _, err := db.ExecContext(t.Context(), s); err != nil {
			t.Fatalf("SQLite refuses %s: %v", s, err)
		}
	}
	rows, err := db.QueryContext(t.Context(), `SELECT id, tier, c5, async FROM zz_cache ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type row struct {
		id    string
		tier  sql.NullString
		c5    sql.NullInt64
		async sql.NullInt64
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.tier, &r.c5, &r.async); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []row{
		{id: "a", tier: sql.NullString{String: "priority", Valid: true}, c5: sql.NullInt64{Int64: 12, Valid: true}, async: sql.NullInt64{Int64: 1, Valid: true}},
		{id: "c"},
	}
	if len(got) != len(want) {
		t.Fatalf("the view read %+v, want %+v: a, whose 12 is under 100 as an integer, and c, which has no cache_5m", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}
