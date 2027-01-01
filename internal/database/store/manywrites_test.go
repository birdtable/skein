//go:build cgo

package store

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's history written whole goes in as PutEvent and Append write each
// row, one transaction for the lot, in its order, and all of it or none:
// many events, one of them with content, and many ledger lines, each sealed
// onto the one before. An event PutEvent refuses, or a line that is not the
// next link, refuses every row beside it.
//
// What it costs when this fails: a made-up fleet of three weeks is hundreds
// of thousands of transactions and takes the best part of an hour to write;
// or a batch that fails leaves half a history, or writes it out of order.
func TestAFleetsHistoryGoesInAsOneTransactionInOrderOrNotAtAll(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenFleetWriter(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	ev := func(id string, i int) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: at.Add(time.Duration(i) * time.Second), Project: "acme", Agent: "builder-2", Kind: "PreToolUse", Src: "hook"}
	}
	payload := []byte("a tool's answer, too large for its row")
	withContent := ev("e2", 2)
	withContent.DataBlob, withContent.DataBytes = digestOf(payload), len(payload)

	before := w.commits.Load()
	if err := w.PutEvents(ctx, []spec.EventPut{{Event: ev("e1", 1)}, {Event: withContent, Payload: payload}, {Event: ev("e3", 3)}}); err != nil {
		t.Fatal(err)
	}
	if n := w.commits.Load() - before; n != 1 {
		t.Errorf("three events took %d transactions, want 1", n)
	}
	var got []string
	rows, err := w.s.db.QueryContext(ctx, `SELECT id FROM events ORDER BY "at"`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		got = append(got, id)
	}
	_ = rows.Close()
	var held int
	_ = w.s.db.QueryRowContext(ctx, "SELECT count(*) FROM content WHERE digest = ?", digestOf(payload)).Scan(&held)
	if len(got) != 3 || got[0] != "e1" || got[2] != "e3" || held != 1 {
		t.Errorf("events %v and %d content rows, want e1, e2, e3 and one", got, held)
	}
	bad := ev("e5", 5)
	bad.Kind = ""
	if err := w.PutEvents(ctx, []spec.EventPut{{Event: ev("e4", 4)}, {Event: bad}}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a batch with an event PutEvent refuses: %v", err)
	}
	var n int
	if _ = w.s.db.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&n); n != 3 {
		t.Errorf("the refused batch left %d rows, want the 3 before it", n)
	}

	var lines [][]byte
	prev := ledger.Genesis
	for i := range 4 {
		b := sealed(t, "acme", int64(i+1), "start", prev)
		var l ledger.Line
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		lines, prev = append(lines, b), l.Hash
	}
	before = w.commits.Load()
	h, err := w.AppendLines(ctx, lines[:3])
	if err != nil || h.Seq != 3 {
		t.Fatalf("three lines: head %+v, %v", h, err)
	}
	if n := w.commits.Load() - before; n != 1 {
		t.Errorf("three lines took %d transactions, want 1", n)
	}
	// the fourth line, and one that is no link of the chain: neither is taken
	if _, err := w.AppendLines(ctx, [][]byte{lines[3], sealed(t, "acme", 9, "stop", ledger.Genesis)}); !errors.Is(err, ErrRefusedLine) {
		t.Errorf("a batch with a line that is not the next link: %v", err)
	}
	if h, err := w.AppendLines(ctx, lines[3:]); err != nil || h.Seq != 4 {
		t.Errorf("the fourth line after the refused batch: head %+v, %v", h, err)
	}
	if r := verify(t, w); r.First != nil || r.Lines != 4 {
		t.Errorf("the chain after the batches: %+v", r)
	}
}
