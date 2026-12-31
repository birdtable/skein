//go:build cgo

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// aLine is a line of box's with more, its members after a comma.
func aLine(more string) []byte {
	return []byte(`{"project":"acme","machine":"box","action":"watch"` + more + `}`)
}

// endsAlike fails t where the end of box's chain as held is not the bytes the
// store writes, past each of after.
func endsAlike(t *testing.T, a *asked, when string, after ...uint64) {
	t.Helper()
	for _, n := range after {
		if got, want := ledgerPast(t, a.db, n), ledgerPast(t, a.store, n); got != want {
			t.Errorf("%s, past %d: held %q\nstored %q", when, n, got, want)
		}
	}
}

// A line the Engine writes is added to what it holds, byte for byte as the
// store writes it, and nothing is asked again, whether skein-database's stream
// tells of the line before the write is answered or after. One it is told of
// and was not given, of another writer, is read.
//
// What it costs when this fails: every round asks for the line it has just
// written, or decides on a ledger that lacks a line.
func TestTheEnginesOwnLineIsAddedToTheLedgerHeld(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	ctx := t.Context()
	var late atomic.Bool // the stream's word comes after the write's answer
	var kept []spec.Moved
	a.store.Announce(func(moved []spec.Moved) {
		if late.Load() {
			kept = append(kept, moved...)
			return
		}
		a.db.Moved(moved)
	})
	record := func(more string) {
		t.Helper()
		if err := a.db.RecordLine(ctx, "acme", aLine(more)); err != nil {
			t.Fatal(err)
		}
	}
	record(`,"at":"2026-01-03T03:04:05Z"`)
	record(`,"at":"2026-01-03T03:04:05Z"`)
	endsAlike(t, a, "first read", 1)
	a.sent()
	for i, more := range []string{
		`,"at":"2026-01-03T03:04:05.123456789Z","agent":"builder-1","reason":"a \"quoted\" <word> & é"`,
		`,"at":"2026-01-03T04:04:05+01:00","agent":"","session":"","class":"redacted"`,
		`,"at":"2026-01-03T03:04:05Z","minutes":4,"take":{"job":"check","command":"task check","waited_s":9},"new":[1,null]`,
	} {
		for _, after := range []bool{false, true} {
			late.Store(after)
			record(more)
			endsAlike(t, a, fmt.Sprintf("line %d", i), 1, 2, 3)
			a.db.Moved(kept)
			kept = nil
			endsAlike(t, a, fmt.Sprintf("line %d, told late %t", i, after), 1, 4, 99)
		}
	}
	if sent := a.sent(); slices.Contains(sent, "LedgerAfter") {
		t.Errorf("its own lines had the ledger asked for again: %v", sent)
	}
	late.Store(false)
	if err := a.store.RecordLine(ctx, "acme", aLine(`,"at":"2026-01-03T03:04:06Z"`)); err != nil {
		t.Fatal(err)
	}
	record(`,"at":"2026-01-03T03:04:07Z"`) // the next but one after what is held
	a.sent()
	endsAlike(t, a, "after another's line", 1, 8, 9)
	if sent := a.sent(); !slices.Equal(sent, []string{"LedgerAfter"}) {
		t.Errorf("after another's line it asked %v, want the ledger once", sent)
	}
}

// A line whose answer was lost is stored and, sent again, answers with none, so
// what is held is let go and read again: the line is in it, once.
//
// What it costs when this fails: a line the Engine wrote is not in the ledger
// its round reads, until a restart.
func TestALineWhoseAnswerWasLostIsReadAgain(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	record := func() {
		t.Helper()
		if err := a.db.RecordLine(t.Context(), "acme", aLine(`,"at":"2026-01-03T03:04:05Z"`)); err != nil {
			t.Fatal(err)
		}
	}
	record()
	record()
	endsAlike(t, a, "first read", 1)
	a.sent()
	var lost atomic.Bool
	a.after(func(name string) error {
		if name == sealLine && !lost.Swap(true) {
			return databaseclient.ErrNoAnswer
		}
		return nil
	})
	record()
	endsAlike(t, a, "after an answer was lost", 1, 2)
	if sent := a.sent(); !slices.Equal(sent, []string{sealLine, sealLine, "LedgerAfter"}) {
		t.Errorf("sent %v, want the line twice and the ledger once", sent)
	}
	if n := strings.Count(ledgerPast(t, a.db, 1), "\n"); n != 2 {
		t.Errorf("past the first line %d lines, want 2", n)
	}
}

// What is held of a chain stays within its size: the oldest lines go as new
// ones come, a read past them asks nothing, and one that reaches further back
// asks for the ledger.
//
// What it costs when this fails: a fleet that runs for a month has its whole
// ledger in the Engine's memory, or a reader further back misses lines.
func TestTheLedgerHeldStaysWithinItsSize(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	long := aLine(`,"at":"2026-01-03T03:04:05Z","reason":"` + strings.Repeat("why ", 2000) + `"`)
	for i := range 20 {
		if err := a.db.RecordLine(t.Context(), "acme", long); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			endsAlike(t, a, "first read", 1)
			a.sent()
		}
	}
	endsAlike(t, a, "at the end", 15, 19, 20)
	if sent := a.sent(); slices.Contains(sent, "LedgerAfter") {
		t.Errorf("lines still held were asked for: %v", sent)
	}
	held := a.db.kept.ledger.tails["box"]
	size := 0
	for _, l := range held.lines {
		size += len(l.text)
	}
	if size > tailMost || size != held.size || held.after == 1 || held.lines[0].seq != held.after+1 {
		t.Errorf("held %d bytes, said %d, of at most %d, past %d", size, held.size, tailMost, held.after)
	}
	endsAlike(t, a, "further back", 1)
	if sent := a.sent(); !slices.Equal(sent, []string{"LedgerAfter"}) {
		t.Errorf("a read further back asked %v, want the ledger", sent)
	}
}

// Lines come to the held end one at a time, so what is told, answered and read
// may each be ahead of the others: it is given out only where it reaches all
// that was told, and never again after it was let go while it was read.
//
// What it costs when this fails: a round reads a ledger that lacks the last
// line, whose agent it then starts a second time.
func TestAHeldEndShortOfWhatWasToldIsNotGivenOut(t *testing.T) {
	t.Parallel()
	line := func(seq int) string { return fmt.Sprintf(`{"machine":"box","seq":%d}`+"\n", seq) }
	answer := func(seq int) spec.DatabaseAnswer {
		raw, err := spec.WriteDatabaseValue([]byte(line(seq)))
		if err != nil {
			t.Fatal(err)
		}
		return spec.DatabaseAnswer{Results: []json.RawMessage{raw}}
	}
	told := func(seq uint64) spec.Moved { return spec.Moved{Table: spec.MovedLedger, Machine: "box", Line: seq} }
	held := func(h *heldLedger) bool { _, ok, _ := h.past("box", 5); return ok }
	for _, c := range []struct {
		what string
		do   func(h *heldLedger)
		want bool
	}{
		{"nothing more", func(*heldLedger) {}, true},
		{"the last line told", func(h *heldLedger) { h.moved(told(6)) }, true},
		{"one more told", func(h *heldLedger) { h.moved(told(7)) }, false},
		{"one more told and answered", func(h *heldLedger) { h.moved(told(7)); h.answered(sealLine, answer(7)) }, true},
		{"one answered past a gap", func(h *heldLedger) { h.answered(sealLine, answer(8)) }, false},
		{"another machine's told", func(h *heldLedger) { h.moved(spec.Moved{Table: spec.MovedLedger, Machine: "other", Line: 9}) }, true},
		{"a move that names no line", func(h *heldLedger) { h.moved(spec.Moved{Table: spec.MovedLedger}) }, false},
		{"a drop while it is read again", func(h *heldLedger) {
			_, _, drops := h.past("box", 5)
			h.drop()
			h.hold("box", 5, []byte(line(6)), drops)
		}, false},
		{"a shorter read that ends late", func(h *heldLedger) { h.answered(sealLine, answer(7)); h.hold("box", 5, []byte(line(6)), 0) }, true},
	} {
		h := &heldLedger{}
		h.hold("box", 5, []byte(line(6)), 0)
		c.do(h)
		if got := held(h); got != c.want {
			t.Errorf("%s: given out %t, want %t", c.what, got, c.want)
		}
	}
	if (&heldLedger{}).answered(sealLine, spec.DatabaseAnswer{Refused: spec.RefusalOf(errors.New("no"))}) {
		t.Error("a refused line is taken for one stored")
	}
	if (&heldLedger{}).answered("HoldNote", answer(7)) {
		t.Error("the answer of a write that is not a line's own is taken for a line")
	}
}
