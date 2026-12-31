//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// message is t's context as the write of the message numbered n has it.
func message(t *testing.T, n uint64) context.Context {
	t.Helper()
	return spec.WithSentWrite(t.Context(), spec.SentWrite{Run: "r-1", Number: n})
}

// toolEvent is a tool call's event of builder-2 with the id.
func toolEvent(id string, at time.Time) spec.SpoolEvent {
	return spec.SpoolEvent{ID: id, TS: at, Project: "acme", Agent: "builder-2", Session: "s-1", Kind: spec.SpoolToolBefore, Src: "hook"}
}

// counted is a write that counts its runs in n and answers with the count.
func counted(n, into *int) write {
	return func(context.Context, *sql.Tx) error {
		*n++
		*into = *n
		return nil
	}
}

// A message or an event sent again, or both, is stored once and answered
// without an error, alone in its transaction as among others.
//
// What it costs when this fails: skein-engine sends a write again after a lost
// answer, is refused, and drops or repeats what an agent did.
func TestWhatIsSentAgainIsStoredOnce(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	for _, c := range []struct {
		name    string
		message uint64
		event   string
	}{
		{"first", 1, "e-1"},
		{"the message again", 1, "e-1"},
		{"the event again", 2, "e-1"},
		{"the message again, with another event", 1, "e-2"},
		{"new after them", 3, "e-3"},
	} {
		if err := w.PutEvent(message(t, c.message), toolEvent(c.event, at), nil); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
	}
	if err := w.PutEvent(t.Context(), toolEvent("e-3", at), nil); err != nil {
		t.Fatalf("the event again, of no message: %v", err)
	}
	if m, e := rowCount(t, w, "sent_writes", "true"), rowCount(t, w, "events", "true"); m != 3 || e != 2 {
		t.Errorf("%d messages and %d events stored, want 3 and 2: e-2 came with a message already stored", m, e)
	}
}

// In a batch where a message and an event are held already, and one of each
// comes twice, every other write lands exactly once and each caller gets its
// own answer: a held message's is its first one, its write not made again.
//
// What it costs when this fails: one message sent again loses or doubles what
// other agents wrote in the same moment, or answers one caller with another's.
func TestABatchWithRowsHeldAnswersEachItsOwn(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	var ran, first int
	if err := w.queueAnswered(message(t, 1), "", &first, counted(&ran, &first)); err != nil {
		t.Fatal(err)
	}
	if err := w.PutEvent(message(t, 2), toolEvent("e-1", at), nil); err != nil {
		t.Fatal(err)
	}
	put := func(n uint64, id string) write {
		wr, err := eventWrite(toolEvent(id, at), nil)
		if err != nil {
			t.Fatal(err)
		}
		return w.once(message(t, n), wr)
	}
	// its runs start at 40, so its answer is no other's
	again, other := 0, 0
	otherRan := 40
	refused := errors.New("refused for itself")
	errs := w.s.commit(t.Context(), []write{
		put(3, "e-2"),
		w.answering(message(t, 1), &again, counted(&ran, &again)), // the message is held
		put(4, "e-1"), // the event is held
		put(2, "e-1"), // both are
		put(5, "e-3"),
		put(5, "e-3"), // both came just before, in this batch
		func(context.Context, *sql.Tx) error { return refused },
		w.answering(message(t, 6), &other, counted(&otherRan, &other)),
	})
	for i, err := range errs {
		if want := map[int]error{6: refused}[i]; !errors.Is(err, want) || want == nil && err != nil {
			t.Errorf("write %d answered %v, want %v", i, err, want)
		}
	}
	if ran != 1 || first != 1 || again != 1 {
		t.Errorf("the held message's write ran %d times and answered %d, then %d, want once and 1 both times", ran, first, again)
	}
	if other != otherRan {
		t.Errorf("the other message answered %d, want its last run's %d", other, otherRan)
	}
	if m := rowCount(t, w, "sent_writes", "true"); m != 6 {
		t.Errorf("%d messages stored, want 6", m)
	}
	for _, id := range []string{"e-1", "e-2", "e-3"} {
		if n := eventRows(t, w, id); n != 1 {
			t.Errorf("%s is stored %d times, want once", id, n)
		}
	}
}

// Where skein-database ends between a batch's rollback and its second try,
// nothing of the batch is stored and no write is said to be refused, and the
// same messages sent again to the next one are stored once each.
//
// What it costs when this fails: a write is taken for stored, or for a row the
// record refuses, and never sent again: what the agent did is gone.
func TestAnEndBeforeTheSecondTryStoresNothing(t *testing.T) {
	t.Parallel()
	d, at := paths.Dirs{State: isolate.TempDir(t)}, at0(t)
	w, err := OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if err := w.PutEvent(message(t, 1), toolEvent("e-1", at), nil); err != nil {
		t.Fatal(err)
	}
	batch := func(w *Writer) (ws []write) {
		for i, id := range []string{"e-2", "e-1", "e-3"} {
			wr, err := eventWrite(toolEvent(id, at), nil)
			if err != nil {
				t.Fatal(err)
			}
			ws = append(ws, w.once(message(t, uint64(i+2)), wr))
		}
		return ws
	}
	ctx, end := context.WithCancel(t.Context())
	ws := batch(w)
	held := ws[1]
	ws[1] = func(ctx context.Context, tx *sql.Tx) error {
		defer end() // the first try is refused, and the end comes before the second
		return held(ctx, tx)
	}
	for i, err := range w.s.commit(ctx, ws) {
		if err == nil || errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("write %d answered %v, want an error that is not a refused row", i, err)
		}
	}
	if m, e := rowCount(t, w, "sent_writes", "true"), rowCount(t, w, "events", "true"); m != 1 || e != 1 {
		t.Errorf("%d messages and %d events stored after the end, want the 1 and 1 from before", m, e)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Close() })
	for i, err := range next.s.commit(t.Context(), batch(next)) {
		if err != nil {
			t.Errorf("write %d sent again answered %v", i, err)
		}
	}
	if m, e := rowCount(t, next, "sent_writes", "true"), rowCount(t, next, "events", "true"); m != 4 || e != 3 {
		t.Errorf("%d messages and %d events stored once sent again, want 4 and 3", m, e)
	}
}

// A write alone is made again only for a new row refused: another error of its
// is answered after one run, and an event the record's own check refuses is
// still a refused row.
//
// What it costs when this fails: a write that fails is made twice, or an event
// no database will ever take is sent again without end.
func TestAnotherErrorIsNotMadeAgain(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	failed, runs := errors.New("the write failed"), 0
	err := w.queue(t.Context(), func(context.Context, *sql.Tx) error { runs++; return failed })
	if !errors.Is(err, failed) || runs != 1 {
		t.Errorf("the write answered %v after %d runs, want its own error after 1", err, runs)
	}
	e := toolEvent("e-1", at)
	long := sql.NullString{String: `{"a":"` + strings.Repeat("a", maxFields) + `"}`, Valid: true}
	err = w.queue(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return insertEvent(ctx, tx, e, long) })
	if !errors.Is(err, spec.ErrRefusedRow) || eventRows(t, w, "e-1") != 0 {
		t.Errorf("an event longer than its row holds answered %v, want a refused row and none stored", err)
	}
}

// A new message and its event are put by plain inserts: neither statement that
// looks for a held row runs until one is held.
//
// What it costs when this fails: DuckDB builds a hash table for each row of
// each hook call again, most of a busy fleet's skein-database.
func TestANewRowIsPutByAPlainInsert(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	rec := &recorder{max: 100}
	w.s.hot.rec.Store(rec)
	defer w.s.hot.rec.Store(nil)
	looks := func(n uint64) (found int) {
		if err := w.PutEvent(message(t, n), toolEvent("e-1", at), nil); err != nil {
			t.Fatal(err)
		}
		stmts, _ := rec.take()
		for _, s := range stmts {
			if s.q == sentAgain || s.q == eventAgain {
				found++
			}
		}
		return found
	}
	if n := looks(1); n != 0 {
		t.Errorf("a new message and event ran %d statements that look for a held row, want none", n)
	}
	if n := looks(2); n != 2 {
		t.Errorf("an event sent again ran %d statements that look for a held row, want both", n)
	}
}
