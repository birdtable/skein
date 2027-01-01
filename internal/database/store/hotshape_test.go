//go:build cgo

package store

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// counts is how many hot statements the store has prepared, and how many
// runs reused one.
func counts(w *Writer) (prepared, reused int64) {
	return w.s.hot.prepared.Load(), w.s.hot.reused.Load()
}

// A hot statement's NULLs are written in the text it is prepared by, and the
// values left are bound in their order.
//
// What it costs when this fails: a NULL is bound, and DuckDB plans the
// statement again on every run, which was most of what an event's row cost;
// or a value goes to another's column.
func TestAHotStatementsNullsAreWrittenInItsText(t *testing.T) {
	t.Parallel()
	const q = `INSERT INTO t (a, b, c, d) VALUES (?, CAST(? AS VARCHAR), ?, ?)`
	s := nullShape{q: q, nulls: 1<<1 | 1<<3}
	if got, want := s.text(), `INSERT INTO t (a, b, c, d) VALUES (?, CAST(NULL AS VARCHAR), ?, NULL)`; got != want {
		t.Errorf("the text with its second and fourth values NULL is\n%s, want\n%s", got, want)
	}

	c := &hotConn{stmts: map[nullShape]driver.Stmt{}, shapes: map[string]int{}}
	if got, left := c.shaped(stateRead, []driver.NamedValue{{Ordinal: 1}, {Ordinal: 2}}); got.nulls != 0 || len(left) != 2 {
		t.Errorf("a read given two NULLs writes NULLs %b and binds %d values, want none written: it is planned again all the same", got.nulls, len(left))
	}
	args := make([]driver.NamedValue, eventWidth)
	for i := range args {
		args[i] = driver.NamedValue{Ordinal: i + 1, Value: fmt.Sprint(i)}
	}
	args[2].Value, args[21].Value = nil, nil
	got, bound := c.shaped(eventRow, args)
	if want := (nullShape{q: eventRow, nulls: 1<<2 | 1<<21}); got != want {
		t.Errorf("the shape of an event's row with no session and no size is %b, want %b", got.nulls, want.nulls)
	}
	if n := strings.Count(got.text(), "?"); n != len(bound) || n != eventWidth-2 {
		t.Fatalf("%d values are bound to a text of %d, want %d of each", len(bound), n, eventWidth-2)
	}
	for i, v := range bound {
		if v.Value == nil || v.Ordinal != i+1 {
			t.Errorf("the value bound in place %d is %v as number %d, want one that is not NULL, in its place", i+1, v.Value, v.Ordinal)
		}
	}
}

// Past maxShapes of one statement, a run binds its NULLs to the one
// statement prepared with none written, and prepares no more.
//
// What it costs when this fails: a statement of many columns that may be
// NULL is prepared once for each set of them, and the database's memory grows
// with every one.
func TestAHotStatementKeepsAFewShapes(t *testing.T) {
	t.Parallel()
	c := &hotConn{stmts: map[nullShape]driver.Stmt{}, shapes: map[string]int{}}
	args := func(nulls uint64) []driver.NamedValue {
		out := make([]driver.NamedValue, eventWidth)
		for i := range out {
			out[i] = driver.NamedValue{Ordinal: i + 1, Value: "x"}
			if nulls&(1<<i) != 0 {
				out[i].Value = nil
			}
		}
		return out
	}
	for n := range uint64(maxShapes) {
		s, _ := c.shaped(eventRow, args(n+1))
		c.stmts[s] = nil
		c.shapes[s.q]++
	}
	s, bound := c.shaped(eventRow, args(1<<20))
	if s != (nullShape{q: eventRow}) || len(bound) != eventWidth {
		t.Errorf("one shape more writes NULLs %b and binds %d values, want none written and %d bound", s.nulls, len(bound), eventWidth)
	}
	if s, _ := c.shaped(eventRow, args(1)); s.nulls != 1 {
		t.Errorf("a shape already prepared writes NULLs %b, want its own, 1", s.nulls)
	}
}

// Rows with the same values NULL run from one prepared statement, and what
// they hold is what was put: a NULL where there was none, the data as JSON.
//
// What it costs when this fails: the writer plans every event's row, or an
// event is kept with a value it did not have.
func TestEventsOfOneShapeArePreparedOnce(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	put := func(i int) {
		t.Helper()
		e := spec.SpoolEvent{ID: fmt.Sprint("e-", i), TS: at, Project: "acme", Agent: "builder-2", Kind: "tool.pre", Src: "hook",
			Session: "s-1", Data: map[string]any{"tool": "Bash"}}
		if err := w.PutEvent(t.Context(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	put(0)
	conns := int64(w.s.db.Stats().OpenConnections)
	prepared, _ := counts(w)
	const more = 20
	for i := range more {
		put(i + 1)
	}
	again, reused := counts(w)
	opened := int64(w.s.db.Stats().OpenConnections) - conns
	if again-prepared > prepared*opened {
		t.Errorf("%d more events of one shape prepared %d statements on %d new connections, want none but theirs", more, again-prepared, opened)
	}
	if reused < more {
		t.Errorf("%d events reused a prepared statement %d times, want at least once each", more+1, reused)
	}
	var n int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM events WHERE session_id = 's-1' AND step_id IS NULL
		AND pid IS NULL AND json_extract_string(fields, '$.tool') = 'Bash'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != more+1 {
		t.Errorf("%d events are held as they were put, want %d", n, more+1)
	}
}

// An upsert puts a row where none was, and every column of it in place of
// the one its key holds, a NULL too; another key's row stays as it is.
//
// What it costs when this fails: an agent's binding or state keeps what was
// there before, and its next start resumes the wrong session.
func TestAnUpsertPutsARowInPlaceOfItsKeys(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	pid := 41
	for _, b := range []spec.Binding{
		{Project: "acme", Agent: "builder-2", SessionID: "s-1", Transcript: "/box/s-1.jsonl", PID: &pid, At: at, Step: 3, InTurn: true},
		{Project: "acme", Agent: "hub", SessionID: "s-h", Cwd: "/box/hub", At: at},
		{Project: "acme", Agent: "builder-2", SessionID: "s-2", At: at.Add(time.Minute)},
	} {
		if err := w.PutBinding(t.Context(), b); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Bindings(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d bindings are held, want one an agent, 2", len(got))
	}
	for _, b := range got {
		switch b.Agent {
		case "builder-2":
			if b.SessionID != "s-2" || b.Transcript != "" || b.PID != nil || b.Step != 0 || b.InTurn || !b.At.Equal(at.Add(time.Minute)) {
				t.Errorf("builder-2's binding is %+v, want the second one whole, nothing of the first", b)
			}
		default:
			if b.SessionID != "s-h" || b.Cwd != "/box/hub" {
				t.Errorf("hub's binding is %+v, want it as it was put", b)
			}
		}
	}
}

// A transaction a failed statement has aborted is rolled back, its
// connection is free for the next, and nothing of it is held.
//
// What it costs when this fails: one refused row leaves the writer's
// connection in a dead transaction, and every write after it fails.
func TestAFailedTransactionRollsBackAndTheNextRuns(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	digest := strings.Repeat("a1", 32)
	for range 3 {
		tx, err := w.s.db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(t.Context(), contentRow, digest, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(t.Context(), contentRow, digest, []byte("x")); err == nil {
			t.Fatal("a second row of one digest was put, want it refused")
		}
		if err := tx.Rollback(); err != nil {
			t.Fatalf("roll back an aborted transaction: %v", err)
		}
	}
	var n int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM content WHERE digest = ?`, digest).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d rows of a transaction rolled back are held, want none", n)
	}
}

// No hot statement has an ON CONFLICT, but the second try of one whose first
// is a plain INSERT (putNew), and a session's row, put once a session's
// start and end.
//
// What it costs when this fails: DuckDB plans the statement again on every
// run, prepared or not, at many times what the row costs.
func TestNoHotStatementIsPlannedAgainForItsConflict(t *testing.T) {
	t.Parallel()
	for q := range hotTexts {
		plain, _, conflict := strings.Cut(q, " ON CONFLICT")
		if conflict && q != sessionRow && !isHot(plain) {
			t.Errorf("a hot statement has an ON CONFLICT and no plain INSERT tried first:\n%s", q)
		}
	}
}

// A hot INSERT's parameters are each of a type its values come as.
//
// What it costs when this fails: DuckDB plans the INSERT again on every run,
// and the row of each message the Engine sends cost twice what it does.
func TestEveryHotInsertTakesItsValuesAsTheyCome(t *testing.T) {
	t.Parallel()
	w, ctx := fleetWriter(t), t.Context()
	c, err := w.s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	// what the driver binds a Go value as: every whole number is a BIGINT
	comes := []duckdb.Type{
		duckdb.TYPE_BIGINT, duckdb.TYPE_DOUBLE, duckdb.TYPE_BOOLEAN,
		duckdb.TYPE_VARCHAR, duckdb.TYPE_BLOB, duckdb.TYPE_TIMESTAMP_TZ,
	}
	for q, values := range hotTexts {
		if values == 0 {
			continue // planned on every run, whatever its types
		}
		if err := c.Raw(func(conn any) error {
			p, err := conn.(*hotConn).innerConn.PrepareContext(ctx, q)
			if err != nil {
				return err
			}
			defer func() { _ = p.Close() }()
			for i := 1; i <= p.NumInput(); i++ {
				is, err := p.(*duckdb.Stmt).ParamType(i)
				if err != nil {
					return err
				}
				if !slices.Contains(comes, is) {
					t.Errorf("parameter %d is of DuckDB's type %d, which no value comes as: cast it\n%s", i, is, q)
				}
			}
			return nil
		}); err != nil {
			t.Errorf("%v\n%s", err, q)
		}
	}
}
