//go:build cgo

package store

import (
	"database/sql"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The reads made for each agent every time the fleet is read, its binding,
// its held notes and its launch, run from statements prepared once on a
// connection and read what was written; and a second read of one, on the
// connection while the first's rows are still open, is planned as any other
// statement and reads the same.
//
// What it costs when this fails: DuckDB parses, binds and plans each of
// these reads again every time, about a fifth of what the Engine spends in
// a 10 s sample of a fleet of 40; or a read run again on a statement whose
// rows are open stops the Engine (the driver refuses it with a panic).
func TestTheHotReadsArePreparedOnceAConnection(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	b := spec.Binding{Schema: 2, Project: "acme", Agent: "builder-2", SessionID: "s-1", At: at}
	l := spec.Launch{Project: "acme", Agent: "builder-2", Session: "s-1", At: at}
	n := spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-2", ID: "send-1", At: at, From: "hub", Text: "take it"}
	if err := w.PutBinding(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := w.PutLaunch(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := w.HoldNote(ctx, n); err != nil {
		t.Fatal(err)
	}
	prepared0, reused0 := w.s.hot.prepared.Load(), w.s.hot.reused.Load()
	const rounds = 20
	for range rounds {
		if got, err := w.Binding(ctx, "acme", "builder-2"); err != nil || got.SessionID != "s-1" {
			t.Fatalf("binding %+v, %v; want session s-1", got, err)
		}
		if got, ok, err := w.Launch(ctx, "acme", "builder-2"); err != nil || !ok || got.Session != "s-1" {
			t.Fatalf("launch %+v, %v, %v; want session s-1", got, ok, err)
		}
		if got, err := w.HeldNotes(ctx, "acme", "box", "builder-2"); err != nil || len(got) != 1 || got[0].ID != "send-1" {
			t.Fatalf("held notes %+v, %v; want send-1", got, err)
		}
	}
	conns := int64(w.s.db.Stats().OpenConnections)
	prepared, reused := w.s.hot.prepared.Load()-prepared0, w.s.hot.reused.Load()-reused0
	if prepared > 3*conns || prepared+reused < 3*rounds {
		t.Errorf("the reads prepared %d times and reused %d times over %d connections, want at most %d prepared (3 a connection) and %d runs in all",
			prepared, reused, conns, 3*conns, 3*rounds)
	}

	c, err := w.s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	first, err := c.QueryContext(ctx, heldNotes, "acme", "box", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	// run again on the statement whose rows are open, the driver's read
	// never returns, so the second read has a bound of its own
	type read struct {
		rows *sql.Rows
		err  error
	}
	got := make(chan read, 1)
	go func() {
		rows, err := c.QueryContext(ctx, heldNotes, "acme", "box", "builder-2")
		got <- read{rows, err}
	}()
	var second *sql.Rows
	select {
	case r := <-got:
		if r.err != nil {
			t.Fatalf("a second read while the first's rows are open: %v", r.err)
		}
		second = r.rows
	case <-time.After(30 * time.Second):
		t.Fatal("a second read while the first's rows are open did not return within 30s")
	}
	for name, rows := range map[string]interface {
		Next() bool
		Close() error
	}{"first": first, "second": second} {
		k := 0
		for rows.Next() {
			k++
		}
		if err := rows.Close(); err != nil || k != 1 {
			t.Errorf("the %s read gave %d rows (%v), want 1", name, k, err)
		}
	}
	if got, err := w.HeldNotes(ctx, "acme", "box", "builder-2"); err != nil || len(got) != 1 {
		t.Errorf("held notes after both closed: %+v, %v", got, err)
	}
}

// A hook's decision, its row and its line on the chain, runs from statements
// prepared once a connection, and writes the same rows.
//
// What it costs when this fails: every tool call of every agent has DuckDB
// parse, bind and plan the decision's statements again.
func TestTheDecisionsStatementsArePreparedOnceAConnection(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	prepared0, reused0 := w.s.hot.prepared.Load(), w.s.hot.reused.Load()
	const rounds = 20
	for i := range rounds {
		d := spec.Decision{ID: "q" + string(rune('a'+i)), Project: "acme", Machine: "box", Agent: "builder-2", Rule: "gate",
			Hook: "PreToolUse", Outcome: spec.DecisionAllow, Asked: at, Decided: at}
		if err := w.PutDecision(ctx, d, nil); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := w.s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM decisions) + (SELECT count(*) FROM ledger)`).Scan(&n); err != nil || n != 2*rounds {
		t.Fatalf("%d decisions and ledger lines, %v; want %d", n, err, 2*rounds)
	}
	conns := int64(w.s.db.Stats().OpenConnections)
	prepared, reused := w.s.hot.prepared.Load()-prepared0, w.s.hot.reused.Load()-reused0
	const perDecision = 9 // begin, seen, source, row, head, content held, content, ledger row, commit
	if prepared > perDecision*conns || reused < (perDecision-2)*(rounds-1) {
		t.Errorf("the decisions prepared %d times and reused %d times over %d connections, want at most %d prepared and %d reused",
			prepared, reused, conns, perDecision*conns, (perDecision-2)*(rounds-1))
	}
}

// What a hook call's messages write besides an event, the message's own row,
// a binding and what an agent shows, runs from statements prepared once a
// connection.
//
// What it costs when this fails: DuckDB plans the same few statements again
// for each write of a busy fleet, which was a third of all it planned.
func TestAMessagesStatementsArePreparedOnceAConnection(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	prepared0, reused0 := w.s.hot.prepared.Load(), w.s.hot.reused.Load()
	const rounds = 20
	for i := range rounds {
		ctx := spec.WithSentWrite(t.Context(), spec.SentWrite{Run: "r-1", Number: uint64(i + 1)})
		if err := w.PutBinding(ctx, spec.Binding{Schema: 2, Project: "acme", Agent: "builder-2", SessionID: "s-1", At: at.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM sent_writes`).Scan(&n); err != nil || n != rounds {
		t.Fatalf("%d messages kept, %v; want %d", n, err, rounds)
	}
	conns := int64(w.s.db.Stats().OpenConnections)
	prepared, reused := w.s.hot.prepared.Load()-prepared0, w.s.hot.reused.Load()-reused0
	const perMessage = 2 // the message's row, the binding's
	if reused < perMessage*(rounds-conns) {
		t.Errorf("the messages prepared %d times and reused %d times over %d connections, want at least %d reused",
			prepared, reused, conns, perMessage*(rounds-conns))
	}
}
