//go:build cgo

package store

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The machine's events go in as one statement of many rows, all of them or
// none, and read back in their order: a skein agent run's nine events are one
// statement, read by their times as every reader orders them ("at", id),
// an id put twice, in the batch or before it, keeps the row put first, and a
// batch that one of its later statements fails leaves no row.
//
// What it costs when this fails: every hook's run records are a statement
// a row, each planned again, which was a fifth of the Engine's database
// time; or a failed batch leaves half a run's record, or puts it out of order.
func TestTheMachinesEventsGoInAsOneStatementInOrderOrNotAtAll(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := at0(t)
	ev := func(id, kind string, i int) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: at.Add(time.Duration(i) * time.Second), Kind: kind, Src: "cli", Machine: "box"}
	}

	if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{ev("held", "cli.run.start", 0)}); err != nil {
		t.Fatal(err)
	}
	var run []spec.SpoolEvent
	for i := range 9 {
		run = append(run, ev("r"+strconv.Itoa(9-i), "cli.run.span", i)) // ids against their times, so the order read is the times'

	}
	run[4] = ev("r7", "cli.run.again", 4) // r7 again, after its first
	run[6] = ev("held", "cli.run.again", 6)
	before := w.s.hot.ran.Load()
	if err := w.PutMachineEvents(ctx, run); err != nil {
		t.Fatal(err)
	}
	if ran := w.s.hot.ran.Load() - before; ran != 2 { // the rows, and r7's second in a wave of its own
		t.Errorf("a run's nine events took %d statements, want 2: the rows, and an id's second in its own", ran)
	}
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, kind FROM events ORDER BY "at", id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			t.Fatal(err)
		}
		got = append(got, id+" "+kind)
	}
	_ = rows.Close()
	want := []string{"held cli.run.start", "r9 cli.run.span", "r8 cli.run.span", "r7 cli.run.span", "r6 cli.run.span",
		"r4 cli.run.span", "r2 cli.run.span", "r1 cli.run.span"}
	if !slices.Equal(got, want) {
		t.Errorf("events hold, in their order:\n%q\nwant\n%q", got, want)
	}

	var big []spec.SpoolEvent
	for i := range batchRows + 1 {
		big = append(big, ev("b"+strconv.Itoa(i), "cli.run.span", i))
	}
	big = append(big, spec.SpoolEvent{ID: "past", TS: time.Date(300000, 1, 1, 0, 0, 0, 0, time.UTC), Kind: "cli.run.span", Src: "cli", Machine: "box"})
	if err := w.PutMachineEvents(ctx, big); err == nil {
		t.Fatal("a batch with a time the database can't hold was put")
	}
	var n int
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE id LIKE 'b%' OR id = 'past'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a batch whose second statement failed left %d rows (%v), want none", n, err)
	}
}
