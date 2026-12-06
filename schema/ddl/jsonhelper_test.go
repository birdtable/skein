package ddl

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/record"
)

// Each JSON helper renders to the text its dialect reads a key with: SQLite
// json_extract cast to the helper's type, PostgreSQL the column cast to
// jsonb and read with ->> or ->. A brace that holds no helper of the three,
// or is left open, is refused, naming it; one in a literal or a comment is
// no helper. That the texts give equal values is held in SQLite by
// internal/index's TestJSONHelpersReadAFixtureRowInSQLite, and in
// PostgreSQL by the differential test (13.3).
//
// What it costs when this fails: a view reads a key one way on SQLite and
// another on PostgreSQL, or a typo in a helper reaches a store as SQL.
func TestJSONHelpers(t *testing.T) {
	t.Parallel()
	view := `SELECT id, {json:native:service_tier} AS tier, {jsonint:native:cache_5m} AS c5, ` +
		`{jsonbool:native:async} AS async FROM tool_calls WHERE note = '{json:x:y}' -- {not:a:helper}`
	want := map[Dialect]string{
		SQLite: `SELECT id, CAST(json_extract(native, '$.service_tier') AS TEXT) AS tier, ` +
			`CAST(json_extract(native, '$.cache_5m') AS INTEGER) AS c5, ` +
			`(CASE json_type(native, '$.async') WHEN 'true' THEN 1 WHEN 'false' THEN 0 END) AS async ` +
			`FROM tool_calls WHERE note = '{json:x:y}' -- {not:a:helper}`,
		Postgres: `SELECT id, ((native::jsonb)->>'service_tier') AS tier, ` +
			`CAST((native::jsonb)->>'cache_5m' AS BIGINT) AS c5, ` +
			`(CASE (native::jsonb)->'async' WHEN 'true'::jsonb THEN 1 WHEN 'false'::jsonb THEN 0 END) AS async ` +
			`FROM tool_calls WHERE note = '{json:x:y}' -- {not:a:helper}`,
	}
	for d, w := range want {
		got, err := RenderJSON(d, view)
		if err != nil || got != w {
			t.Errorf("%T:\n got %s (%v)\nwant %s", d, got, err, w)
		}
	}
	if got, err := RenderJSON(Postgres, `SELECT {json:user:name} FROM t`); err != nil || !strings.Contains(got, `("user"::jsonb)`) {
		t.Errorf("a column PostgreSQL reserves is not quoted: %s (%v)", got, err)
	}
	for _, bad := range []string{
		`SELECT {jsonfloat:native:speed} FROM t`,
		`SELECT {json:native} FROM t`,
		`SELECT {json:native:a.b} FROM t`,
		`SELECT {json:native:cache_5m FROM t`,
		`SELECT {JSON:native:cache_5m} FROM t`,
	} {
		for _, d := range []Dialect{SQLite, Postgres} {
			if got, err := RenderJSON(d, bad); err == nil {
				t.Errorf("%T rendered %q as %q: no helper of the three", d, bad, got)
			}
		}
	}
	if _, err := RenderJSON(nil, view); err == nil {
		t.Error("a dialect with no helpers rendered them")
	}
}

// A view's text that reads JSON in a dialect's own words, json_extract,
// ->> or ->, is refused by the subset lint, naming the helpers; the same
// view through a helper is in the subset. Every registered view reads JSON
// through the helpers alone.
//
// What it costs when this fails: a view runs on SQLite and fails on
// PostgreSQL, whose JSON columns are text, the first time a shared store
// reads it.
func TestNoJSONFunctionsInViews(t *testing.T) {
	t.Parallel()
	view := func(sql string) record.View {
		return record.View{Name: "zz_cache", SQL: sql, Reads: []string{"api_calls"}, Returns: []string{"id", "c5"}}
	}
	for _, own := range []string{
		`SELECT id, json_extract(native, '$.cache_5m') AS c5 FROM api_calls`,
		`SELECT id, native ->> 'cache_5m' AS c5 FROM api_calls`,
		`SELECT id, (native::jsonb)->>'cache_5m' AS c5 FROM api_calls`,
	} {
		err := view(own).Check()
		if err == nil || !strings.Contains(err.Error(), "{json:col:key}") {
			t.Errorf("the lint let %q through, or did not name the helpers: %v", own, err)
		}
	}
	if err := view(`SELECT id, {jsonint:native:cache_5m} AS c5 FROM api_calls`).Check(); err != nil {
		t.Errorf("a view through a helper is refused: %v", err)
	}
	for _, v := range record.Views() {
		if err := record.Lint("view "+v.Name, v.SQL); err != nil {
			t.Error(err)
		}
		for _, d := range []Dialect{SQLite, Postgres} {
			if _, err := RenderJSON(d, v.SQL); err != nil {
				t.Errorf("view %s: %v", v.Name, err)
			}
		}
	}
}
