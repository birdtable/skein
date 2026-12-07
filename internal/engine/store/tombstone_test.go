//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// erasure is the sealed ledger line, line seq of machine box after prev,
// that erases the piece removed, as spoil leaves its tombstone.
func erasure(t *testing.T, seq int64, prev string, removed []byte, spoil func(*ledger.Tombstone)) []byte {
	t.Helper()
	ts := ledger.Tombstone{
		Project: "acme", EntityKind: "content", EntityID: digestOf(removed), Field: "bytes",
		Why: "erasure_request", By: "operator", Kept: ledger.KeptDigest, Removed: removed,
		At: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
	}
	if spoil != nil {
		spoil(&ts)
	}
	l, err := ts.Line()
	if err != nil {
		t.Fatal(err)
	}
	l.Machine, l.Seq = "box", seq
	l, err = ledger.Seal(prev, l)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// rowsOf counts the rows of content found by digest.
func rowsOf(t *testing.T, w *Writer, digest string) int {
	t.Helper()
	var n int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM content WHERE digest = ?`, digest).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// withPiece is a fleet's writer holding one ledger line and one event whose
// data is the piece it returns.
func withPiece(t *testing.T) (*Writer, spec.Head, []byte) {
	t.Helper()
	w := fleetWriter(t)
	head := chain(t, w, "acme", 1)
	piece := []byte(`{"out":"` + strings.Repeat("p", 9000) + `"}`)
	e := spec.SpoolEvent{ID: "e1", TS: at0(t), Project: "acme", Kind: "stop", Src: "hook",
		DataBlob: digestOf(piece), DataBytes: len(piece)}
	if err := w.PutEvent(t.Context(), e, piece); err != nil {
		t.Fatal(err)
	}
	return w, head, piece
}

// An erasure removes the piece, writes its tombstones row and takes its
// ledger line, which the chain check then finds whole. The event keeps the
// digest it named.
//
// What it costs when this fails: a person's data stays after it was said to
// be erased, or goes with no record of who erased it and why.
func TestAnErasureRemovesThePieceAndRecordsIt(t *testing.T) {
	t.Parallel()
	w, head, piece := withPiece(t)
	got, err := w.Tombstone(t.Context(), erasure(t, 2, head.Hash, piece, nil))
	if err != nil {
		t.Fatal(err)
	}
	if n := rowsOf(t, w, digestOf(piece)); n != 0 {
		t.Errorf("content holds %d rows of the erased piece", n)
	}
	var row string
	var line uint64
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT concat_ws(' ', id, entity_kind, entity_id, field, why, "by", kept,
		ledger_machine), ledger_seq FROM tombstones`).Scan(&row, &line); err != nil {
		t.Fatal(err)
	}
	if want := got.Hash + " content " + digestOf(piece) + " bytes erasure_request operator digest box"; row != want || line != 2 {
		t.Errorf("tombstones holds %q at line %d, want %q at 2", row, line, want)
	}
	var named sql.NullString
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT data_digest FROM events WHERE id = 'e1'`).Scan(&named); err != nil || named.String != digestOf(piece) {
		t.Errorf("the event names %q (%v), want the digest it named", named.String, err)
	}
	if rep := verify(t, w); rep.First != nil || rep.Lines != 2 {
		t.Errorf("the chain after the erasure: %d lines, %+v", rep.Lines, rep.First)
	}
}

// An erasure that cannot be made whole writes nothing: a piece that is a
// ledger line's payload is kept and said to be, and a line that is not the
// next link, names no held piece or is no erasure of content is refused.
//
// What it costs when this fails: the chain check fails for good on a piece
// it can no longer read, or a ledger line records an erasure that never
// happened.
func TestAnErasureThatCannotBeWholeWritesNothing(t *testing.T) {
	t.Parallel()
	w, head, piece := withPiece(t)
	ctx := t.Context()
	var payload []byte
	if err := w.s.db.QueryRowContext(ctx, `SELECT c.bytes FROM ledger l JOIN content c
		ON c.digest = lower(hex(l.payload_digest))`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Tombstone(ctx, erasure(t, 2, head.Hash, payload, nil)); !errors.Is(err, ErrKeptForChain) {
		t.Errorf("erasing a ledger line's payload: %v, want ErrKeptForChain", err)
	}
	for what, line := range map[string][]byte{
		"not the next link": erasure(t, 3, head.Hash, piece, nil),
		"no held piece":     erasure(t, 2, head.Hash, []byte("never held here"), nil),
		"another entity":    erasure(t, 2, head.Hash, piece, func(ts *ledger.Tombstone) { ts.EntityKind = "event" }),
		"a why in words":    erasure(t, 2, head.Hash, piece, func(ts *ledger.Tombstone) { ts.Why = "they asked" }),
		"another digest":    erasure(t, 2, head.Hash, piece, func(ts *ledger.Tombstone) { ts.Removed = []byte("something else") }),
		"no tombstone":      sealed(t, "acme", 2, "park", head.Hash),
	} {
		if _, err := w.Tombstone(ctx, line); !errors.Is(err, ErrRefusedLine) {
			t.Errorf("%s: %v, want ErrRefusedLine", what, err)
		}
	}
	var tombstones int
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM tombstones`).Scan(&tombstones); err != nil || tombstones != 0 {
		t.Errorf("tombstones holds %d rows (%v), want none", tombstones, err)
	}
	if h, err := w.Head(ctx, "box"); err != nil || h != head {
		t.Errorf("the head is %+v (%v), want %+v", h, err, head)
	}
	if rowsOf(t, w, digestOf(piece)) != 1 || rowsOf(t, w, digestOf(payload)) != 1 {
		t.Error("a refused erasure removed content")
	}
}

// The writer commits what waits at once in one transaction: an event that
// brings the same bytes in the erasure's transaction, or after it, holds
// them again, never naming a piece that is not there.
//
// What it costs when this fails: an event written beside an erasure loses
// its data with no record that it did.
func TestTheSameBytesCapturedAfterAnErasureAreHeld(t *testing.T) {
	t.Parallel()
	w, head, piece := withPiece(t)
	ctx := t.Context()
	var h spec.Head
	again := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO content (digest, bytes) VALUES (?, ?) ON CONFLICT (digest) DO NOTHING`,
			digestOf(piece), piece)
		return err
	}
	for _, err := range w.s.commit(ctx, []write{tombstoneWrite(erasure(t, 2, head.Hash, piece, nil), &h), again}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := rowsOf(t, w, digestOf(piece)); n != 1 {
		t.Errorf("content holds %d rows of the bytes captured with their erasure, want 1", n)
	}
}
