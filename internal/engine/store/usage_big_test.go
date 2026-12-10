//go:build cgo

package store

import (
	"database/sql"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// bigHistory fills db with a fleet's month: 300 sessions of 30 agents, each
// working three tickets at a time over 200 tickets, 800 calls a session, and
// most tickets merged. It is a bigger fixture, not a burner: the rows are
// what a month of the live fleet keeps.
func bigHistory(t *testing.T, db *sql.DB, start time.Time, sessions, calls int) {
	t.Helper()
	ms := start.UnixMilli()
	for _, q := range []string{
		`INSERT INTO sessions (id, machine, kind, project, agent, parent_session_id, started_at, ended_at, source_id)
		 SELECT 's' || i, 'box', 'main', 'acme', 'a' || (i % 30), NULL, epoch_ms(` + num(ms) + ` + i * 1700000), NULL, 1
		   FROM range(` + strconv.Itoa(sessions) + `) t(i)`,
		`INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out, reasoning_out, cache_read, cache_write, native, machine, source_id, at_offset)
		 SELECT 'c' || i || '_' || j, 's' || i, j, epoch_ms(` + num(ms) + ` + i * 1700000 + j * 60000), 'm-a', 100, 50, 0, 1000, 200, '{}', 'box', 1, i * 1000 + j
		   FROM range(` + strconv.Itoa(sessions) + `) t(i), range(` + strconv.Itoa(calls) + `) u(j)`,
		`INSERT INTO work (session_id, how, from_at, to_at, ticket, source_id, at_offset)
		 SELECT 's' || i, h.how, epoch_ms(` + num(ms) + ` + i * 1700000 + k * 3000000), epoch_ms(` + num(ms) + ` + i * 1700000 + (k + 1) * 3000000),
		        'acme/acme#' || ((i * 3 + k) % 200), 1, i * 10 + k * 3 + h.o
		   FROM range(` + strconv.Itoa(sessions) + `) t(i), range(20) u(k), (VALUES ('dispatch', 0), ('branch', 1)) h(how, o)`,
		`INSERT INTO outcomes (ticket, "at", kind, ref, machine, source_id, at_offset)
		 SELECT 'acme/acme#' || i, epoch_ms(` + num(ms+30*24*3600*1000) + `), 'merged', 'c' || i, 'box', 1, i FROM range(160) t(i)`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("the fixture: %v\n%s", err, q)
		}
	}
}

// status's usage read over a month of the fleet, nine million calls, answers
// in under a second, which leaves status under its 2 seconds with the rest of
// its reads: the open items' tokens are read
// from the calls that can reach an open item, not from every call of the
// history.
//
// What it costs when this fails: skein status waits seconds for its tokens
// and holds the Engine's two threads from the intake meanwhile.
func TestUsageOverAMonthAnswersInASecond(t *testing.T) { //nolint:paralleltest // its clock is of the read alone, beside nothing
	// Not parallel: a clock on a read is of the read alone. Beside the package's
	// other tests, a hosted runner's few cores gave it 1.04 s for a read of 0.2 s.
	db := viewDB(t, workViews)
	to := time.UnixMilli(1795141200000)
	bigHistory(t, db, to.Add(-30*24*time.Hour), 6000, 1500)
	ask := spec.UsageAsk{Project: "acme", Day: to.Add(-24 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to}
	// The best of three reads: a hosted runner's other packages' tests take its cores
	// for a read or two, and the bound is for what the read costs, not what it waited for.
	var took time.Duration
	var got spec.FleetUsage
	for range 3 {
		began := time.Now()
		var err error
		if got, err = usageOf(t.Context(), db, ask); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(began); took == 0 || d < took {
			took = d
		}
	}
	t.Logf("usage took %s over %d items", took, len(got.Items))
	if took > time.Second {
		t.Errorf("usage took %s, over 1s", took)
	}
}

func num(n int64) string { return strconv.FormatInt(n, 10) }

// The open items' tokens, read from the calls that can reach an open item,
// are those of every call of the history: the same items and the same sums.
//
// What it costs when this fails: skein usage shows an open item with tokens
// of another item's calls, or leaves one out.
func TestUsageOfOpenItemsIsTheWholeHistorys(t *testing.T) {
	t.Parallel()
	db := viewDB(t, workViews)
	to := time.UnixMilli(1795141200000)
	bigHistory(t, db, to.Add(-30*24*time.Hour), 200, 300)
	// a subagent of s1 and the hub's own session in the data set already there
	//nolint:gosec // a made-up number in a test's own fixture
	if _, err := db.ExecContext(t.Context(), `INSERT INTO sessions (id, machine, kind, project, agent, parent_session_id, started_at, source_id)
		VALUES ('sub1', 'box', 'subagent', 'acme', 'a1', 's1', epoch_ms(`+num(to.Add(-20*24*time.Hour).UnixMilli())+`), 1)`); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // a made-up number in a test's own fixture
	if _, err := db.ExecContext(t.Context(), `INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out, reasoning_out, cache_read, cache_write, native, machine, source_id, at_offset)
		SELECT 'sc' || j, 'sub1', j, epoch_ms(`+num(to.Add(-20*24*time.Hour).UnixMilli())+` + j * 60000), 'm-a', 7, 3, 0, 0, 0, '{}', 'box', 1, 900000 + j FROM range(50) u(j)`); err != nil {
		t.Fatal(err)
	}
	ask := spec.UsageAsk{Project: "acme", Day: to.Add(-24 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to}
	got, err := usageOf(t.Context(), db, ask)
	if err != nil {
		t.Fatal(err)
	}
	src, err := withViews(false, "call_ticket_v", "ticket_outcome_v")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(t.Context(), src+` SELECT s.agent, t.ticket,
		sum(CASE WHEN `+readCall+` THEN c.tokens_in + c.tokens_out + c.cache_write ELSE 0 END),
		sum(CASE WHEN NOT `+readCall+` THEN 1 ELSE 0 END)
		FROM call_ticket_v t JOIN api_calls c ON c.id = t.call_id JOIN sessions s ON s.id = c.session_id
		WHERE s.project = ? AND s.agent IS NOT NULL AND c."at" <= ?
		  AND NOT EXISTS (SELECT 1 FROM ticket_outcome_v o WHERE o.ticket = t.ticket AND o.ended IN ('merged', 'closed_unmerged'))
		GROUP BY s.agent, t.ticket ORDER BY s.agent, t.ticket`, ask.Project, ask.To.UTC())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var want []spec.ItemTokens
	for rows.Next() {
		var it spec.ItemTokens
		if err := rows.Scan(&it.Agent, &it.Item, &it.Tokens, &it.UnreadCalls); err != nil {
			t.Fatal(err)
		}
		want = append(want, it)
	}
	if len(want) < 100 || !reflect.DeepEqual(got.Items, want) {
		t.Errorf("%d open items over the narrowed calls, %d over every call of the history", len(got.Items), len(want))
	}
}
