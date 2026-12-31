//go:build cgo

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// sweepDay is the day the tests' sweeps run; old is past a 30-day cut-off
// and fresh inside it.
func sweepDay() time.Time { return time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC) }
func cutoff() time.Time   { return sweepDay().AddDate(0, 0, -30) }
func old() time.Time      { return sweepDay().AddDate(0, 0, -90) }
func fresh() time.Time    { return sweepDay().AddDate(0, 0, -2) }

// sqlExec runs q on w's database, failing the test.
func sqlExec(t *testing.T, w *Writer, q string, a ...any) {
	t.Helper()
	if _, err := w.s.db.ExecContext(t.Context(), q, a...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// rowCount is how many rows of table match where.
func rowCount(t *testing.T, w *Writer, table, where string, a ...any) int {
	t.Helper()
	var n int
	if err := w.s.db.QueryRowContext(t.Context(), fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s`, table, where), a...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// aSession writes session id's detail at at, prefix naming its rows: a
// step, an event, an api call and a tool call made in it, and the session's
// total where total.
func aSession(t *testing.T, w *Writer, id, prefix string, at time.Time, total bool) {
	t.Helper()
	sqlExec(t, w, `INSERT INTO sessions (id, machine, kind, started_at, source_id) VALUES (?, 'box', 'main', ?, 1) ON CONFLICT DO NOTHING`, id, at)
	sqlExec(t, w, `INSERT INTO steps (id, session_id, seq, started_at, source_id, at_offset) VALUES (?, ?, 1, ?, 1, 0)`, prefix+"-step", id, at)
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src, session_id, step_id) VALUES (?, ?, 'hook', 'claude', ?, ?)`, prefix+"-ev", at, id, prefix+"-step")
	sqlExec(t, w, `INSERT INTO api_calls (id, session_id, seq, "at", machine, source_id, at_offset, step_id) VALUES (?, ?, 1, ?, 'box', 1, 0, ?)`,
		prefix+"-api", id, at, prefix+"-step")
	sqlExec(t, w, `INSERT INTO tool_calls (id, session_id, "at", tool, source_id, at_offset, step_id, api_call_id) VALUES (?, ?, ?, 'Bash', 1, 0, ?, ?)`,
		prefix+"-tool", id, at, prefix+"-step", prefix+"-api")
	if total {
		sqlExec(t, w, `INSERT INTO session_totals (session_id, model, tokens_in, tokens_out, thinking, cache_read, cache_write, web_searches, "at", source_id, at_offset)
			VALUES (?, 'opus', 1, 1, 0, 0, 0, 0, ?, 1, 0) ON CONFLICT DO NOTHING`, id, at)
	}
}

// detailOf is how many rows of the detail tables prefix's session holds.
func detailOf(t *testing.T, w *Writer, prefix string) int {
	t.Helper()
	n := 0
	for _, tb := range []string{"steps", "events", "api_calls", "tool_calls"} {
		n += rowCount(t, w, tb, `id LIKE ?`, prefix+"-%")
	}
	return n
}

// Detail older than the cut-off goes, of a session whose total is written
// and of none; newer detail, the facts and a detail row a kept fact names
// stay.
//
// What it costs when this fails: the sweep deletes what a decision or a
// message points at, or a session's facts, or never frees the detail.
func TestSweepAgesDetailOnly(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	aSession(t, w, "s-old", "old", old(), true)
	aSession(t, w, "s-new", "new", fresh(), true)
	aSession(t, w, "s-held", "held", old(), true)
	sqlExec(t, w, `INSERT INTO decisions (id, kind, "by", outcome, source_id, tool_call_id) VALUES ('d1', 'guard', 'hook', 'allow', 1, 'held-tool')`)
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) VALUES ('lone', ?, 'engine', 'skein')`, old())

	got, err := w.Sweep(t.Context(), cutoff())
	if err != nil {
		t.Fatal(err)
	}
	if n := detailOf(t, w, "old"); n != 0 {
		t.Errorf("an old(), totalled session keeps %d rows of detail, want none", n)
	}
	if n := detailOf(t, w, "new"); n != 4 {
		t.Errorf("a fresh session keeps %d rows of detail, want 4", n)
	}
	if rowCount(t, w, "events", `id = 'lone'`) != 0 {
		t.Error("an old event of no session was kept")
	}
	for _, id := range []string{"held-tool", "held-api", "held-step"} {
		if rowCount(t, w, "tool_calls", `id = ?`, id)+rowCount(t, w, "api_calls", `id = ?`, id)+rowCount(t, w, "steps", `id = ?`, id) != 1 {
			t.Errorf("%s, which a kept decision names, went", id)
		}
	}
	if n := rowCount(t, w, "sessions", "TRUE") + rowCount(t, w, "session_totals", "TRUE") + rowCount(t, w, "decisions", "TRUE"); n != 7 {
		t.Errorf("the facts hold %d rows after the sweep, want the 7 written", n)
	}
	deleted := map[string]int64{}
	for _, s := range got {
		deleted[s.Table] = s.Deleted
		if !s.Cutoff.Equal(cutoff()) {
			t.Errorf("%s's cut-off %s, want %s", s.Table, s.Cutoff, cutoff())
		}
	}
	if want := map[string]int64{"events": 3, "tool_calls": 1, "api_calls": 1, "steps": 1, "content": 0}; !maps.Equal(deleted, want) {
		t.Errorf("deleted %v, want %v", deleted, want)
	}
}

// A payload goes once no event and no ledger line names it: an old,
// totalled session's, after its event went. One a fresh event names stays,
// so does one an old and a fresh event share, and so does a ledger line's,
// which the chain reads back whole.
//
// What it costs when this fails: the events go and their payloads, the
// bulk of a fleet's file, stay for good, so neither keep_days nor the size
// limit shrinks the file.
func TestSweepDeletesContentNoRowNames(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	ctx := t.Context()
	payload := func(bytes string) string {
		t.Helper()
		sum := sha256.Sum256([]byte(bytes))
		d := hex.EncodeToString(sum[:])
		sqlExec(t, w, `INSERT INTO content (digest, bytes) VALUES (?, ?)`, d, []byte(bytes))
		return d
	}
	aSession(t, w, "s-old", "old", old(), true)
	aSession(t, w, "s-new", "new", fresh(), true)
	gone, kept, shared := payload("gone"), payload("kept"), payload("shared")
	for _, e := range []struct {
		id, session, digest string
		at                  time.Time
	}{{"old-big", "s-old", gone, old()}, {"old-shared", "s-old", shared, old()}, {"new-big", "s-new", kept, fresh()}, {"new-shared", "s-new", shared, fresh()}} {
		sqlExec(t, w, `INSERT INTO events (id, "at", kind, src, session_id, data_digest, data_bytes) VALUES (?, ?, 'hook', 'claude', ?, ?, 1)`,
			e.id, e.at, e.session, e.digest)
	}
	line, err := json.Marshal(ledger.Line{Machine: "box", At: old(), Project: "acme", Action: ledger.Started, Agent: "hub", Reason: "the roster"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RecordLine(ctx, "acme", line); err != nil {
		t.Fatal(err)
	}

	got, err := w.Sweep(ctx, cutoff())
	if err != nil {
		t.Fatal(err)
	}
	if rowCount(t, w, "content", `digest = ?`, gone) != 0 {
		t.Error("the payload only a swept event named was kept")
	}
	for name, d := range map[string]string{"kept": kept, "shared": shared} {
		if rowCount(t, w, "content", `digest = ?`, d) != 1 {
			t.Errorf("the %s payload, which a fresh event names, went", name)
		}
	}
	if n := rowCount(t, w, "content", "TRUE"); n != 3 {
		t.Errorf("content holds %d rows after the sweep, want the fresh events' 2 and the ledger line's", n)
	}
	if lines := chainOf(t, w); len(lines) != 1 || lines[0].Reason != "the roster" {
		t.Errorf("the ledger after the sweep: %v", said(lines))
	}
	var swept *spec.Swept
	for i := range got {
		if got[i].Table == "content" {
			swept = &got[i]
		}
	}
	if swept == nil || swept.Deleted != 1 || !swept.Cutoff.Equal(cutoff()) {
		t.Errorf("the sweep says of content %+v, want 1 row at %s", swept, cutoff())
	}
}

// An old session with no total keeps all its detail, and the sweep counts
// it as waiting, so its line says so.
//
// What it costs when this fails: a session still being read loses the
// detail its total is reconciled against.
func TestSweepKeepsDetailWithoutTotals(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	aSession(t, w, "s-open", "open", old(), false)
	got, err := w.Sweep(t.Context(), cutoff())
	if err != nil {
		t.Fatal(err)
	}
	if n := detailOf(t, w, "open"); n != 4 {
		t.Errorf("a session with no total keeps %d rows of detail, want 4", n)
	}
	var waiting []string
	for _, s := range got {
		if s.Deleted != 0 {
			t.Errorf("%s: %d deleted, want none", s.Table, s.Deleted)
		}
		if s.Waiting > 0 {
			waiting = append(waiting, s.Table)
		}
	}
	slices.Sort(waiting)
	if want := []string{"api_calls", "events", "steps", "tool_calls"}; !slices.Equal(waiting, want) {
		t.Errorf("tables waiting %v, want %v", waiting, want)
	}
	reason := ledger.SweptReason(got[0], spec.SweepRule{KeepDays: 30, From: "machine.toml [store] keep_days"})
	if want := "1 kept, their session has no total yet"; !strings.Contains(reason, want) {
		t.Errorf("the line says %q, want it to say %q", reason, want)
	}
}

// A sweep's lines on the ledger keep its chain whole: the detail is not the
// chain, and the swept lines chain on after the lines before them.
//
// What it costs when this fails: skein fleet history --check fails on every database the
// Engine has swept.
func TestVerifyPassesAfterSweep(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	ctx := t.Context()
	record := func(line []byte, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if err := w.RecordLine(ctx, "acme", line); err != nil {
			t.Fatal(err)
		}
	}
	record(json.Marshal(ledger.Line{Machine: "box", At: old(), Project: "acme", Action: ledger.Started, Agent: "hub", Reason: "the roster"}))
	aSession(t, w, "s-old", "old", old(), true)
	got, err := w.Sweep(ctx, cutoff())
	if err != nil {
		t.Fatal(err)
	}
	rule := spec.SweepRule{KeepDays: 30, From: "skein.toml [record] keep_days", Config: "abc123"}
	for _, s := range got {
		record(ledger.SweptLine("box", "acme", "", sweepDay(), s, rule))
	}
	lines := chainOf(t, w)
	if len(lines) != 1+len(got) || lines[len(lines)-1].Action != ledger.Swept || lines[len(lines)-1].Config != "abc123" {
		t.Errorf("the ledger after the sweep: %v", said(lines))
	}
}

// A day's worth of detail written again and again under a sweep keeps the
// file at the size it settles at: what is swept is given back.
//
// What it costs when this fails: the sweep deletes rows and the file grows
// anyway, which is what the sweep is for.
func TestStoreStopsGrowingAfterSweep(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	path, err := d.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	w, err := OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	size := func() int64 {
		t.Helper()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	var sizes []int64
	for day := range 8 {
		for i := range 300 {
			aSession(t, w, fmt.Sprintf("s-%d-%d", day, i), fmt.Sprintf("d%d-%d", day, i), old(), true)
		}
		if _, err := w.Sweep(t.Context(), cutoff()); err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, size())
	}
	if last, settled := sizes[len(sizes)-1], sizes[3]; last > settled+settled/4 {
		t.Errorf("the file grew from %d to %d bytes under the sweep: %v", settled, last, sizes)
	}
}

// A table of more old rows than one chunk goes whole, in jobs of sweepChunk
// rows each in a commit of its own.
//
// What it costs when this fails: the sweep deletes a table in one
// transaction again, and every request of a database with a long history
// waits behind it, at each start of the engine.
func TestSweepDeletesATableInChunks(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	const rows = 2*sweepChunk + 123
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) SELECT 'bulk-' || i, ?, 'engine', 'skein' FROM range(?) t(i)`, old(), rows)
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) VALUES ('keep', ?, 'engine', 'skein')`, fresh())
	before := w.commits.Load()

	got, err := w.Sweep(t.Context(), cutoff())
	if err != nil {
		t.Fatal(err)
	}
	var deleted int64
	for _, s := range got {
		if s.Table == "events" {
			deleted = s.Deleted
		}
	}
	if deleted != rows {
		t.Errorf("the sweep deleted %d events, want %d", deleted, rows)
	}
	if n := rowCount(t, w, "events", `id = 'keep'`); n != 1 {
		t.Errorf("a fresh event was swept: %d left, want 1", n)
	}
	if jobs := w.commits.Load() - before; jobs < 3 {
		t.Errorf("the sweep took %d commits for %d rows, want one per chunk, at least 3", jobs, rows)
	}
}

// A request waits behind one job of the sweep at most, and that job is small:
// a request queued while another holds the writer runs before the sweep's next
// job, all through a sweep, and no job deletes more than 250 rows of a table
// or 2,500 pieces of content. The test judges the order and the cut, and no
// time: how long a job takes is the machine's.
//
// What it costs when this fails: each tool call made while a fleet's old
// history is deleted waits for a long delete, or is answered without the
// Engine.
func TestARequestWaitsBehindOneShortJobOfTheSweepAtMost(t *testing.T) {
	t.Parallel()
	const jobs, rows, pieces = 20, 250, 2_500
	w := fleetWriter(t)
	sweepJobs := func() int64 {
		t.Helper()
		before := w.commits.Load()
		if _, err := w.Sweep(t.Context(), cutoff()); err != nil {
			t.Fatal(err)
		}
		return w.commits.Load() - before
	}
	fill := func() {
		t.Helper()
		sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) SELECT 'e-' || i, ?, 'engine', 'skein' FROM range(?) t(i)`, old(), jobs*rows)
		sqlExec(t, w, `INSERT INTO content (digest, bytes) SELECT sha256('c-' || i), 'x'::BLOB FROM range(?) t(i)`, 2*pieces)
	}

	none := sweepJobs() // the jobs of a sweep that finds nothing to delete
	fill()
	if got := sweepJobs() - none; got != jobs+2 {
		t.Errorf("%d old events and %d pieces of content went in %d jobs, want %d of %d rows and 2 of %d pieces", jobs*rows, 2*pieces, got, jobs, rows, pieces)
	}

	fill()
	swept := make(chan error, 1)
	go func() {
		_, err := w.Sweep(context.WithoutCancel(t.Context()), cutoff())
		swept <- err
	}()
	held := 0
	for heldBeforeTheSweep(t, w, swept) {
		held++
	}
	if err := <-swept; err != nil {
		t.Fatal(err)
	}
	if held == 0 {
		t.Error("no request was queued while a job of the sweep waited")
	}
}

// heldBeforeTheSweep holds w with one request until the sweep's next job
// waits, queues a second request behind that job, and fails the test where
// anything ran between the two. It is false once no old row is left, when it
// waits for no job: swept is the sweep's end.
func heldBeforeTheSweep(t *testing.T, w *Writer, swept chan error) bool {
	t.Helper()
	var left int
	var first, second int64 // the writer's count of its transactions, as each request ran
	running, release, errs := make(chan struct{}), make(chan struct{}), make(chan error, 2)
	go func() {
		errs <- w.queue(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			first = w.commits.Load()
			err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events) + (SELECT count(*) FROM content)`).Scan(&left)
			close(running)
			<-release
			return err
		})
	}()
	<-running
	if left == 0 {
		close(release)
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		return false
	}
	for *w.below.state(time.Now()).Waiting == 0 {
		if *w.requests.state(time.Now()).Waiting > 0 || len(swept) > 0 {
			close(release)
			t.Fatal("the sweep's next job waits among the requests, or the sweep ended with old rows left")
		}
		runtime.Gosched()
	}
	go func() {
		errs <- w.queue(t.Context(), func(context.Context, *sql.Tx) error {
			second = w.commits.Load()
			return nil
		})
	}()
	for len(w.in) == 0 {
		runtime.Gosched()
	}
	close(release)
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if second != first+1 {
		t.Errorf("%d transactions ran between two requests, want none of the sweep's", second-first-1)
	}
	return true
}
