package record_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // the driver the views run on here

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// callViews is the folder of the made-up data set, written as today's
// index's rows (calls, actions, prices, tool_kinds), and of the goldens:
// what today's call_cost_v and action_cost_v returned over it.
const callViews = "testdata/callviews"

// store is an in-memory SQLite holding every registered table, the data
// set in dir mapped onto the record schema's tables, and the views named,
// in that order, each rendered for SQLite. Today's calls are api_calls: a
// call's cache_5m, cache_1h, web searches, service tier, speed, sidechain
// and branch are native's keys, cache_5m plus cache_1h its cache_write,
// thinking_out its reasoning_out and prompt_id its step_id. Today's
// actions are tool_calls, call_id their api_call_id, and today's agents are
// agent_versions.
func store(t *testing.T, dir string, names ...string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1) // one connection, so one in-memory database
	schema, err := ddl.Render(ddl.SQLite, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, schema)
	files, err := filepath.Glob(filepath.Join(dir, "*.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".tsv")
		if strings.HasSuffix(name, ".golden") {
			continue
		}
		for i, r := range rows(t, file) {
			table := name
			switch name {
			case "agents":
				table = "agent_versions"
			case "calls":
				table = "api_calls"
				native := map[string]any{}
				for _, k := range []string{"cache_5m", "cache_1h", "web_searches", "service_tier", "speed", "branch", "sidechain"} {
					v, ok := r[k]
					delete(r, k)
					switch {
					case !ok:
					case k == "sidechain":
						native[k] = v == "1"
					case k == "service_tier" || k == "speed" || k == "branch":
						native[k] = v
					default:
						n, err := strconv.Atoi(v)
						if err != nil {
							t.Fatal(err)
						}
						native[k] = n
					}
				}
				b, err := json.Marshal(native)
				if err != nil {
					t.Fatal(err)
				}
				r["native"], r["machine"] = string(b), "box"
				r["cache_write"] = fmt.Sprint(native["cache_5m"].(int) + native["cache_1h"].(int))
				rename(r, "thinking_out", "reasoning_out")
				rename(r, "prompt_id", "step_id")
				placed(r, "1", i)
			case "actions":
				table = "tool_calls"
				rename(r, "call_id", "api_call_id")
				placed(r, "2", i)
			}
			cols := make([]string, 0, len(r))
			for k := range r {
				cols = append(cols, k)
			}
			slices.Sort(cols)
			args := make([]any, len(cols))
			for j, k := range cols {
				args[j] = r[k]
			}
			exec(t, db, "INSERT INTO "+table+" ("+strings.Join(cols, ", ")+") VALUES ("+
				strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")+")", args...)
		}
	}
	for _, name := range names {
		i := slices.IndexFunc(record.Views(), func(v record.View) bool { return v.Name == name })
		if i < 0 {
			t.Fatalf("%s is not registered", name)
		}
		body, err := ddl.RenderJSON(ddl.SQLite, record.Views()[i].SQL)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, db, "CREATE VIEW "+name+" AS "+body)
	}
	return db
}

// rename moves r's from to to, where r holds it.
func rename(r map[string]string, from, to string) {
	if v, ok := r[from]; ok {
		r[to] = v
		delete(r, from)
	}
}

// placed gives r a place in a source, source and its row's number i, where
// the data set gives none.
func placed(r map[string]string, source string, i int) {
	if _, ok := r["source_id"]; !ok {
		r["source_id"], r["at_offset"] = source, strconv.Itoa(i)
	}
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatalf("SQLite refuses %.200s: %v", q, err)
	}
}

// rows is the data set's file, a row a map by its header's names, a NULL
// left out.
func rows(t *testing.T, file string) []map[string]string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	head := strings.Split(lines[0], "\t")
	out := make([]map[string]string, 0, len(lines)-1)
	for _, l := range lines[1:] {
		r := map[string]string{}
		for i, f := range strings.Split(l, "\t") {
			if f != "NULL" {
				r[head[i]] = f
			}
		}
		out = append(out, r)
	}
	return out
}

// golden is the golden file of view name in dir against what q returns.
func golden(t *testing.T, db *sql.DB, dir, name, q string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join(dir, name+".golden.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if got := table(t, db, q); got != string(want) {
		t.Errorf("%s over the record schema:\n%s\ntoday's over the index's tables:\n%s", name, got, want)
	}
}

// table is what q returns as the goldens hold it: a header of its columns,
// then a line a row, a value tab-separated, NULL as NULL and a real to nine
// decimals.
func table(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	rs, err := db.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	cols, err := rs.Columns()
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Join(cols, "\t") + "\n"
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		f := make([]string, len(vals))
		for i, v := range vals {
			switch x := v.(type) {
			case nil:
				f[i] = "NULL"
			case float64:
				f[i] = fmt.Sprintf("%.9f", x)
			default:
				f[i] = fmt.Sprint(x)
			}
		}
		out += strings.Join(f, "\t") + "\n"
	}
	if err := rs.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Over one made-up data set, call_cost_v and action_cost_v over api_calls
// and tool_calls return the rows today's index's views of the same names
// return over calls and actions, column for column and cost to nine
// decimals. The set holds calls across two price days, one millisecond
// either side of midnight on the day the price changes, a price from a
// leap day and a call the day before it, a model with no price, cache in
// both tiers, web searches priced and unpriced, and two actions on one
// call. calls_v, which reads the ticket views, is held the same way over
// the ticket views' data set (views_work_test.go), every column of
// today's, at_utc to the second. The goldens were taken once from today's
// views over the same rows.
//
// What it costs when this fails: a reader of the record schema is shown
// another cost or another action's share than today's index shows it for
// the same calls, and a price change moves a day's calls to the wrong price.
func TestCallViewsEqualTheOld(t *testing.T) {
	t.Parallel()
	db := store(t, callViews, "call_cost_v", "action_cost_v")
	golden(t, db, callViews, "call_cost_v", `SELECT call_id, model, at, priced, currency, cost FROM call_cost_v ORDER BY call_id`)
	golden(t, db, callViews, "action_cost_v", `SELECT action_id, call_id, session_id, kind, tool, out_share, in_share FROM action_cost_v ORDER BY action_id`)
	t.Run("calls_v", func(t *testing.T) {
		t.Parallel()
		db := store(t, workViews, workViewNames...)
		golden(t, db, workViews, "calls_v", `SELECT * FROM calls_v ORDER BY id`)
	})
}

// The ticket's unpriced = 1 is priced = 0, the column's name kept: a call
// with no price on its day is priced 0 with a NULL cost, never a cost of 0,
// whether its model has no price at all or none yet on its day. A priced
// call whose cache tiers were not read has a NULL cost too, never one that
// leaves the cache out.
//
// What it costs when this fails: a sum of cost counts an unpriced call as
// free, and a day's spend reads lower than it was.
func TestUnpricedIsNotZero(t *testing.T) {
	t.Parallel()
	db := store(t, callViews, "call_cost_v")
	exec(t, db, `INSERT INTO api_calls (id, session_id, seq, at, model, tokens_in, tokens_out, cache_read, cache_write,
		machine, source_id, at_offset) VALUES ('c9', 's1', 9, 1794823600000, 'm-a', 1, 1, 1, 10, 'box', 3, 0)`)
	for id, why := range map[string]string{"c4": "a model with no price", "c6": "the day before its model's first price", "c9": "cache tiers unread"} {
		var priced int
		var cost sql.NullFloat64
		if err := db.QueryRowContext(t.Context(), `SELECT priced, cost FROM call_cost_v WHERE call_id = ?`, id).Scan(&priced, &cost); err != nil {
			t.Fatal(err)
		}
		wantPriced := 0
		if id == "c9" {
			wantPriced = 1
		}
		if cost.Valid || priced != wantPriced {
			t.Errorf("%s, %s: priced %d, cost %v; want priced %d and a NULL cost", id, why, priced, cost, wantPriced)
		}
	}
}
