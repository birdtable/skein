package record_test

import (
	"fmt"
	"testing"
	"time"
)

// workViews is the folder of the ticket views' made-up data set, written
// as today's index's rows, and of the goldens: what today's views returned
// over it.
const workViews = "testdata/workviews"

// workViewNames are the views over the ticket data set, each after what it
// reads.
var workViewNames = []string{"call_cost_v", "now_work_v", "work_all_v", "work_v", "subagent_ticket_v", "call_ticket_v", "ticket_outcome_v", "calls_v"} //nolint:gochecknoglobals // a fixed list the tests share

// Over one made-up machine, the six ticket views return the rows today's
// index's views of the same names return. The machine holds two sessions of
// one agent and a NOW line across both, a dispatch and a branch from one
// time, a pr-link and a branch from one time, a newer dispatch after an
// older one ends, a session no agent claims, and subagents two levels down
// from a session with work, one from a session with none, and one with no
// spawn line, so each precedence, the newest of one how, the spawn's
// ticket and no ticket at all are each a row.
//
// What it costs when this fails: a call or a session is charged to another
// ticket than today's index charges it, and a card's tokens move between
// tickets when the store changes.
func TestWorkViewsEqualTheOld(t *testing.T) {
	t.Parallel()
	db := store(t, workViews, workViewNames...)
	for name, order := range map[string]string{
		"now_work_v": "session_id, from_at", "work_all_v": "session_id, from_at, how, source_id, at_offset",
		"work_v": "session_id, from_at", "subagent_ticket_v": "session_id", "call_ticket_v": "call_id",
		"ticket_outcome_v": "ticket",
	} {
		golden(t, db, workViews, name, "SELECT * FROM "+name+" ORDER BY "+order)
	}
}

// A session with no work row, its own or a parent's, has no work_v row and
// its calls no call_ticket_v row: a ticket is never guessed. Here p1 is a
// person's session, sa3 a subagent of it, and m1's first call comes before
// any of m1's work.
//
// What it costs when this fails: a person's own work, or a call before a
// ticket was dispatched, is charged to a ticket.
func TestNoWorkIsNoRow(t *testing.T) {
	t.Parallel()
	db := store(t, workViews, workViewNames...)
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
func TestAtUTCIsTheCallsTimeInUTC(t *testing.T) {
	t.Parallel()
	db := store(t, workViews, workViewNames...)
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
		exec(t, db, `INSERT INTO api_calls (id, session_id, seq, at, model, machine, source_id, at_offset)
			VALUES (?, 'm1', ?, ?, 'm-a', 'box', 9, ?)`, fmt.Sprint("t", i), 100+i, at.UnixMilli(), i)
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
