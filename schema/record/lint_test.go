package record

import (
	"strings"
	"testing"
)

// The lint lets through every statement the subset allows, and refuses
// each word outside it, naming the word and the view, matched whole and in
// any case; a word inside a string literal, a comment or a longer name is
// no use of it (12.3, ruling 69).
//
// What it costs when this fails: a view that runs on SQLite and not on
// PostgreSQL, or one the lint refuses for a column called rowidx, and the
// contract is one dialect's again.
func TestSubsetLint(t *testing.T) {
	allowed := map[string]string{
		"a window function":       `SELECT step_id, sum(tokens_in) OVER (PARTITION BY session_id ORDER BY at ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) AS so_far FROM api_calls`,
		"CASE and COALESCE":       `SELECT CASE WHEN ok = 1 THEN 'ok' ELSE 'failed' END AS outcome, COALESCE(ended_at, @now) - at AS took FROM tool_calls`,
		"||":                      `SELECT session_id || ':' || seq AS id FROM steps`,
		"UNION ALL":               `SELECT id FROM steps UNION ALL SELECT id FROM api_calls`,
		"ON CONFLICT DO UPDATE":   `INSERT INTO minutes (minute, agent, tokens) VALUES (@minute, @agent, @tokens) ON CONFLICT (minute, agent) DO UPDATE SET tokens = minutes.tokens + excluded.tokens`,
		"ON CONFLICT DO NOTHING":  `INSERT INTO sources (id, path) VALUES (@id, @path) ON CONFLICT DO NOTHING RETURNING id`,
		"IS NOT DISTINCT FROM":    `SELECT id FROM runs WHERE work_item IS NOT DISTINCT FROM @item`,
		"days out of the integer": `SELECT started_at / 86400000 AS day, count(*) AS n FROM steps GROUP BY started_at / 86400000`,
		"a JSON helper":           `SELECT {json:fields:tool} AS tool, {jsonint:native:cache_5m} AS c FROM events`,
		"words that only contain one": `SELECT rowidx, globals, typeofs, candidate(x), updated_at, pragmatic, oidc FROM t ` +
			`WHERE kind = 'GLOB' -- rowid and strftime here are a comment
			/* AUTOINCREMENT, :name, ?1 */ AND note = 'it''s INSERT OR ignore'`,
	}
	for name, sql := range allowed {
		if err := Lint("view zz_v", sql); err != nil {
			t.Errorf("%s is in the subset, and the lint refused it: %v", name, err)
		}
	}
	refused := []struct{ word, sql string }{
		{"GLOB", `SELECT id FROM prices WHERE from_day GLOB '[0-9]*'`},
		{"GLOB", `SELECT id FROM prices WHERE from_day glob @p`},
		{"strftime", `SELECT strftime('%Y', at / 1000, 'unixepoch') FROM steps`},
		{"strftime", `SELECT StrFTime ('%s') FROM steps`},
		{"date()", `SELECT date(at) FROM steps`},
		{"date()", `SELECT DATE (at) FROM steps`},
		{"datetime()", `SELECT datetime(at, 'unixepoch') FROM steps`},
		{"typeof", `SELECT typeof(at) FROM steps`},
		{"pragma_", `SELECT name FROM pragma_table_info('steps')`},
		{"pragma_", `PRAGMA journal_mode`},
		{"INSERT OR", `INSERT OR IGNORE INTO steps (id) VALUES (@id)`},
		{"INSERT OR", "insert\n  or replace into steps (id) VALUES (@id)"},
		{"REPLACE INTO", `REPLACE INTO steps (id) VALUES (@id)`},
		{"rowid", `SELECT rowid FROM steps`},
		{"rowid", `SELECT max(ROWID) FROM steps`},
		{"rowid", `SELECT _rowid_ FROM steps`},
		{"AUTOINCREMENT", `CREATE TABLE zz (id INTEGER PRIMARY KEY AUTOINCREMENT)`},
		{"ILIKE", `SELECT id FROM work_items WHERE title ILIKE @t`},
		{"the jsonb operator @>", `SELECT id FROM events WHERE fields @> @f`},
		{"the jsonb operator <@", `SELECT id FROM events WHERE fields <@ @f`},
		{"the jsonb operator #>>", `SELECT fields #>> '{a,b}' FROM events`},
		{"the jsonb operator ?|", `SELECT id FROM events WHERE fields ?| @keys`},
		{"the cast ::", `SELECT at::text FROM steps`},
		{"the JSON operator ->>", `SELECT fields ->> 'tool' AS tool FROM events`},
		{"the JSON operator ->", `SELECT fields -> 'tool' FROM events`},
		{"the JSON function json_extract", `SELECT json_extract(native, '$.cache_5m') FROM api_calls`},
		{"the JSON function JSON_TYPE", `SELECT JSON_TYPE (native, '$.async') FROM tool_calls`},
		{"the JSON function jsonb_typeof", `SELECT jsonb_typeof(fields) FROM events`},
		{"the parameter ?", `SELECT id FROM steps WHERE seq = ?`},
		{"the parameter ?2", `SELECT id FROM steps WHERE seq = ?2`},
		{"the parameter :seq", `SELECT id FROM steps WHERE seq = :seq`},
		{"the parameter $1", `SELECT id FROM steps WHERE seq = $1`},
		{"the parameter $seq", `SELECT id FROM steps WHERE seq = $seq`},
	}
	for _, c := range refused {
		err := Lint("view zz_v", c.sql)
		if err == nil {
			t.Errorf("%s is outside the subset, and the lint let %q through", c.word, c.sql)
			continue
		}
		if !strings.Contains(err.Error(), "view zz_v: "+c.word+" ") {
			t.Errorf("the refusal of %q does not name %s and the view: %v", c.sql, c.word, err)
		}
	}
	if err := Lint("view zz_v", `SELECT rowid, strftime('%s') FROM steps WHERE seq = :seq`); err == nil || strings.Count(err.Error(), "\n") != 2 {
		t.Errorf("three words outside the subset are three lines: %v", err)
	}
}
