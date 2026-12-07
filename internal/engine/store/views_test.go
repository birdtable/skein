//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// The made-up data sets of the record's views, and their goldens: what the
// same views returned over the same rows in SQLite, which holds a time as
// its milliseconds; minutes' golden is counted by hand from its rows.
const (
	callViews       = "../../../schema/record/testdata/callviews"
	workViews       = "../../../schema/record/testdata/workviews"
	jobViews        = "../../../schema/record/testdata/jobviews"
	transcriptViews = "../../../schema/record/testdata/transcriptviews"
	minuteViews     = "../../../schema/record/testdata/minuteviews"
)

// workViewNames are the views over the ticket data set, each after what it
// reads.
var workViewNames = []string{"call_cost_v", "now_work_v", "work_all_v", "work_v", "subagent_ticket_v", "call_ticket_v", "ticket_outcome_v", "calls_v"} //nolint:gochecknoglobals // a fixed list the tests share

// viewDB is a DuckDB database as the store opens one, holding every table of
// the record, the data set in dir mapped onto them, and the views named, in
// that order, each rendered for DuckDB. Today's calls are api_calls: a
// call's cache_5m, cache_1h, web searches, service tier, speed, sidechain
// and branch are native's keys, cache_5m plus cache_1h its cache_write,
// thinking_out its reasoning_out and prompt_id its step_id. Today's actions
// are tool_calls, call_id their api_call_id, and today's agents are
// agent_versions. A time in the data set is its milliseconds.
func viewDB(t *testing.T, dir string, names ...string) *sql.DB {
	t.Helper()
	db := recordDB(t)
	files, err := filepath.Glob(filepath.Join(dir, "*.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".tsv")
		if strings.HasSuffix(name, ".golden") {
			continue
		}
		for i, r := range tsvRows(t, file) {
			table := name
			switch name {
			case "agents":
				table = "agent_versions"
			case "calls":
				table = "api_calls"
				asCall(t, r)
				placed(r, "1", i)
			case "actions":
				table = "tool_calls"
				rename(r, "call_id", "api_call_id")
				placed(r, "2", i)
			}
			insertTSV(t, db, table, r)
		}
	}
	for _, name := range names {
		makeView(t, db, name)
	}
	return db
}

// makeView makes the record's view name through db, rendered for DuckDB.
func makeView(t *testing.T, db interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}, name string,
) {
	t.Helper()
	i := slices.IndexFunc(record.Views(), func(v record.View) bool { return v.Name == name })
	if i < 0 {
		t.Fatalf("%s is not registered", name)
	}
	body, err := ddl.RenderJSON(ddl.DuckDB, record.Views()[i].SQL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "CREATE VIEW "+name+" AS "+body); err != nil {
		t.Fatalf("DuckDB refuses the view %s: %v", name, err)
	}
}

// asCall moves a data set's call onto api_calls' columns.
func asCall(t *testing.T, r map[string]string) {
	t.Helper()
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

// insertTSV writes r into table, each value as its column's type holds it:
// a time from its milliseconds, a bool from 1 or 0.
func insertTSV(t *testing.T, db *sql.DB, table string, r map[string]string) {
	t.Helper()
	i := slices.IndexFunc(record.Tables(), func(tb record.Table) bool { return tb.Name == table })
	if i < 0 {
		t.Fatalf("%s is no table of the record", table)
	}
	tb := record.Tables()[i]
	cols := make([]string, 0, len(r))
	for k := range r {
		cols = append(cols, k)
	}
	slices.Sort(cols)
	args := make([]any, len(cols))
	quoted := make([]string, len(cols))
	for j, k := range cols {
		quoted[j] = `"` + k + `"`
		args[j] = tsvValue(t, columnOf(tb, k), r[k])
	}
	q := "INSERT INTO " + table + " (" + strings.Join(quoted, ", ") + ") VALUES (" + //nolint:gosec // the record's own table and column names; every value is bound
		strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ") + ")"
	if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatalf("DuckDB refuses a %s row %v: %v", table, r, err)
	}
}

// tsvValue is v, a data set's value of column c, as DuckDB takes it.
func tsvValue(t *testing.T, c record.Column, v string) any {
	t.Helper()
	switch c.Type {
	case record.Time:
		ms, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			t.Fatalf("%s: %q is no time in milliseconds", c.Name, v)
		}
		return time.UnixMilli(ms).UTC()
	case record.Bool:
		return v == "1"
	case record.Duration, record.TextList, record.Blob:
		t.Fatalf("%s: a %s is not in the data sets", c.Name, c.Type)
	}
	return v
}

// tsvRows is the data set's file, a row a map by its header's names, a NULL
// left out.
func tsvRows(t *testing.T, file string) []map[string]string {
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
func golden(t *testing.T, db querier, dir, name, q string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join(dir, name+".golden.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if got := asGolden(t, db, q); got != string(want) {
		t.Errorf("%s in DuckDB:\n%s\nin SQLite over the same rows:\n%s", name, got, want)
	}
}

// querier is a database or one of its connections.
type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

// asGolden is what q returns as the goldens hold it: a header of its
// columns, then a line a row, a value tab-separated, NULL as NULL, a time as
// its milliseconds, a bool as 1 or 0 and a real or an amount to nine
// decimals.
func asGolden(t *testing.T, db querier, q string) string {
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
			case time.Time:
				f[i] = strconv.FormatInt(x.UnixMilli(), 10)
			case bool:
				f[i] = map[bool]string{false: "0", true: "1"}[x]
			case float64:
				f[i] = fmt.Sprintf("%.9f", x)
			case duckdb.Decimal:
				f[i] = new(big.Rat).SetFrac(x.Value, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(x.Scale)), nil)).FloatString(9)
			case *big.Int:
				f[i] = x.String()
			case duckdb.Interval:
				t.Fatalf("%s returns an interval in %s, which no golden holds", q, cols[i])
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

// Over the made-up data sets, each of the record's views in DuckDB returns
// the rows it returns in SQLite over the same rows, column for column, a
// time as its milliseconds and a cost to nine decimals: call_cost_v and
// action_cost_v over calls across two price days, one millisecond either
// side of midnight on the day the price changes, a price from a leap day, a
// model with no price, cache in both tiers and two actions on one call; the
// ticket views over two sessions of one agent and a NOW line across both,
// each precedence of work, the newest of one how and subagents two levels
// down; calls_v, every column, at_utc to the second; job_nights_v over
// takes either side of a UTC midnight, one held for less than a second; and
// transcript_register_v over sessions read from a transcript and a spool.
// Every / between two integers in them is an integer, as SQLite's is.
//
// What it costs when this fails: a reader of the record in the store is
// shown another cost, ticket or day than SQLite showed it for the same
// calls, and the move from SQLite changes what a card says.
func TestEveryViewInDuckDBAnswersAsInSQLite(t *testing.T) {
	t.Parallel()
	t.Run("calls", func(t *testing.T) {
		t.Parallel()
		db := viewDB(t, callViews, "call_cost_v", "action_cost_v")
		golden(t, db, callViews, "call_cost_v", `SELECT call_id, model, "at", priced, currency, cost FROM call_cost_v ORDER BY call_id`)
		golden(t, db, callViews, "action_cost_v", `SELECT action_id, call_id, session_id, kind, tool, out_share, in_share FROM action_cost_v ORDER BY action_id`)
	})
	t.Run("work", func(t *testing.T) {
		t.Parallel()
		db := viewDB(t, workViews, workViewNames...)
		for name, order := range map[string]string{
			"now_work_v": "session_id, from_at", "work_all_v": "session_id, from_at, how, source_id, at_offset",
			"work_v": "session_id, from_at", "subagent_ticket_v": "session_id", "call_ticket_v": "call_id",
			"ticket_outcome_v": "ticket", "calls_v": "id",
		} {
			golden(t, db, workViews, name, "SELECT * FROM "+name+" ORDER BY "+order)
		}
	})
	t.Run("jobs", func(t *testing.T) {
		t.Parallel()
		db := viewDB(t, jobViews, "job_nights_v")
		golden(t, db, jobViews, "job_nights_v", "SELECT * FROM job_nights_v ORDER BY night_at, job, command")
	})
	t.Run("transcripts", func(t *testing.T) {
		t.Parallel()
		db := viewDB(t, transcriptViews, "transcript_register_v")
		golden(t, db, transcriptViews, "transcript_register_v", "SELECT * FROM transcript_register_v ORDER BY session")
	})
	t.Run("minutes", func(t *testing.T) {
		t.Parallel()
		db := viewDB(t, minuteViews, "minutes")
		golden(t, db, minuteViews, "minutes", "SELECT * FROM minutes ORDER BY session_id, minute_at, model")
	})
}

// A view made on any connection of the pool divides as SQLite does:
// integer_division is a connection's setting, which the store sets once as
// the database's default before the lock, so a connection opened after the
// first divides as the first does. DuckDB binds a view's division where it
// is made, so the view is made on the later one.
//
// What it costs when this fails: a view answers as SQLite would on one
// connection and in fractions on the next, and a day's spend or a night's
// held seconds depend on which connection a reader was handed.
func TestALaterConnectionDividesAsTheFirst(t *testing.T) {
	t.Parallel()
	db := viewDB(t, jobViews)
	first, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	makeView(t, second, "job_nights_v")
	for _, c := range []*sql.Conn{first, second} {
		golden(t, c, jobViews, "job_nights_v", "SELECT * FROM job_nights_v ORDER BY night_at, job, command")
	}
}

// A session with no work row, its own or a parent's, has no work_v row and
// its calls no call_ticket_v row: a ticket is never guessed. Here p1 is a
// person's session, sa3 a subagent of it, and m1's first call comes before
// any of m1's work.
//
// What it costs when this fails: a person's own work, or a call before a
// ticket was dispatched, is charged to a ticket.
func TestNoWorkIsNoRowInDuckDB(t *testing.T) {
	t.Parallel()
	db := viewDB(t, workViews, workViewNames...)
	for _, q := range []string{
		`SELECT count(*) FROM work_v WHERE session_id IN ('p1', 'sa3')`,
		`SELECT count(*) FROM subagent_ticket_v WHERE session_id = 'sa3'`,
		`SELECT count(*) FROM call_ticket_v WHERE call_id IN ('k1', 'k12', 'k13')`,
		`SELECT count(*) FROM calls_v WHERE id IN ('k1', 'k12', 'k13') AND ticket IS NOT NULL`,
	} {
		var n int
		if err := db.QueryRowContext(t.Context(), q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s: %d, want none", q, n)
		}
	}
}

// calls_v's at_utc is the call's at as Go writes it in UTC, to the second,
// on days the data set has none of: the first millisecond of 1970, leap
// days in 2000 and 2028, the last millisecond of a year and of a February,
// and the March after 2100's February, which has no 29th.
//
// What it costs when this fails: a call is shown on another day than the
// one it was made, and a day's spend counts calls from the day either side.
func TestAtUTCIsTheCallsTimeInUTCInDuckDB(t *testing.T) {
	t.Parallel()
	db := viewDB(t, workViews, workViewNames...)
	ats := []time.Time{
		time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2000, 2, 29, 12, 30, 45, 0, time.UTC),
		time.Date(2026, 12, 31, 23, 59, 59, 999e6, time.UTC),
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2028, 2, 28, 23, 59, 59, 999e6, time.UTC),
		time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC),
		time.Date(2028, 3, 1, 9, 5, 7, 0, time.UTC),
		time.Date(2100, 3, 1, 0, 0, 0, 0, time.UTC),
	}
	for i, at := range ats {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO api_calls (id, session_id, seq, "at", model, machine, source_id, at_offset)
			VALUES (?, 'm1', ?, ?, 'm-a', 'box', 9, ?)`, fmt.Sprint("t", i), 100+i, at, i); err != nil {
			t.Fatal(err)
		}
	}
	for i, at := range ats {
		var got string
		if err := db.QueryRowContext(t.Context(), `SELECT at_utc FROM calls_v WHERE id = ?`, fmt.Sprint("t", i)).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := at.Format(time.DateTime); got != want {
			t.Errorf("at %d: at_utc %s, want %s", at.UnixMilli(), got, want)
		}
	}
}

// The ticket's unpriced = 1 is priced = 0, the column's name kept: a call
// with no price on its day is priced 0 with a NULL cost, never a cost of 0,
// whether its model has no price at all or none yet on its day. A priced
// call whose cache tiers were not read has a NULL cost too, never one that
// leaves the cache out.
//
// What it costs when this fails: a sum of cost counts an unpriced call as
// free, and a day's spend reads lower than it was.
func TestUnpricedIsNotZeroInDuckDB(t *testing.T) {
	t.Parallel()
	db := viewDB(t, callViews, "call_cost_v")
	if _, err := db.ExecContext(t.Context(), `INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out,
		cache_read, cache_write, machine, source_id, at_offset) VALUES ('c9', 's1', 9, ?, 'm-a', 1, 1, 1, 10, 'box', 3, 0)`,
		time.UnixMilli(1794823600000)); err != nil {
		t.Fatal(err)
	}
	for id, why := range map[string]string{"c4": "a model with no price", "c6": "the day before its model's first price", "c9": "cache tiers unread"} {
		var priced int
		var cost any
		if err := db.QueryRowContext(t.Context(), `SELECT priced, cost FROM call_cost_v WHERE call_id = ?`, id).Scan(&priced, &cost); err != nil {
			t.Fatal(err)
		}
		wantPriced := 0
		if id == "c9" {
			wantPriced = 1
		}
		if cost != nil || priced != wantPriced {
			t.Errorf("%s, %s: priced %d, cost %v; want priced %d and a NULL cost", id, why, priced, cost, wantPriced)
		}
	}
}
