package main

// The end of each machine's chain, as held. The Engine writes a line of its
// own on every round, so dropping what is held at each write would have every
// round ask for the line it has just written. A write's answer carries the
// line as the ledger holds it, and it is added where it is the next one.
// skein-database's stream tells of each line by its machine and its place, in
// any order with the answer and several as one, so a held end is given out
// only while it reaches the last place told of. A line skein-database wrote
// itself, or one whose answer was lost, is read again.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// tailMost is how much of one machine's chain is held at most: a command's
// read of a month is not kept in memory for a round that reads an hour.
const tailMost = 64 << 10

// heldLedger is the end of each machine's chain.
type heldLedger struct {
	mu    sync.Mutex
	drops uint64            // how often all of it was let go
	told  map[string]uint64 // the last place on each machine's chain told of
	tails map[string]tail
}

// A tail is a machine's lines past the place after. Its lines are only ever
// added to or let go from the front, so a reader's own slice of them stays
// what it was.
type tail struct {
	after uint64
	lines []ledgerLine
	size  int
}

// A ledgerLine is one line, its newline with it, and its place.
type ledgerLine struct {
	seq  uint64
	text []byte
}

// end is the last place t reaches.
func (t tail) end() uint64 {
	if n := len(t.lines); n > 0 {
		return t.lines[n-1].seq
	}
	return t.after
}

// past is the lines of t past the place after.
func (t tail) past(after uint64) []ledgerLine {
	i, _ := slices.BinarySearchFunc(t.lines, after+1, func(l ledgerLine, seq uint64) int { return cmp.Compare(l.seq, seq) })
	return t.lines[i:]
}

// linesOf is b's lines, and whether each says its place.
func linesOf(b []byte) ([]ledgerLine, bool) {
	var out []ledgerLine
	for text := range bytes.Lines(b) {
		at, ok := placeOf(text)
		if !ok {
			return nil, false
		}
		out = append(out, ledgerLine{seq: at.Seq, text: text})
	}
	return out, true
}

// place is whose chain a line is on, and where.
type place struct {
	Machine string `json:"machine"`
	Seq     uint64 `json:"seq"`
}

func placeOf(line []byte) (at place, ok bool) {
	err := json.Unmarshal(line, &at)
	return at, err == nil && at.Seq > 0 && at.Machine != ""
}

// past is machine's lines past the place after, whether they are held, and the
// drops so far, which hold is given with what is read next.
func (h *heldLedger) past(machine string, after uint64) (lines []ledgerLine, ok bool, drops uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.tails[machine]
	if !ok || after < t.after || t.end() < h.told[machine] {
		return nil, false, h.drops
	}
	return t.past(after), true, h.drops
}

// hold holds read, machine's lines past the place after, read when drops was
// the count. A line written while it read is told of or added all the same.
func (h *heldLedger) hold(machine string, after uint64, read []byte, drops uint64) {
	lines, ok := linesOf(read)
	if !ok || len(read) > tailMost {
		return
	}
	t := tail{after: after, lines: lines, size: len(read)}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.drops != drops {
		return
	}
	was, ok := h.tails[machine]
	if ok && was.after <= t.after && was.end() >= t.end() {
		return
	}
	if h.tails == nil || (!ok && len(h.tails) >= heldKeys) {
		h.tails = map[string]tail{}
	}
	h.tails[machine] = t
}

// tellLocked keeps that machine's chain reaches seq.
func (h *heldLedger) tellLocked(machine string, seq uint64) {
	if h.told == nil {
		h.told = map[string]uint64{}
	}
	h.told[machine] = max(h.told[machine], seq)
}

// moved takes what the stream says of a line: a held end short of it is not
// given out until the line itself comes, or the end is read again.
func (h *heldLedger) moved(m spec.Moved) {
	if m.Machine == "" || m.Line == 0 {
		h.drop()
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tellLocked(m.Machine, m.Line)
}

// answered adds the line the write's answer a carries, and is whether it
// carries one: a refusal, a lost answer and a write sent again have none.
func (h *heldLedger) answered(write string, a spec.DatabaseAnswer) bool {
	var text []byte
	if write != sealLine || a.Refused != nil || len(a.Results) != 1 || spec.ReadDatabaseValue(a.Results[0], &text) != nil {
		return false
	}
	at, ok := placeOf(text)
	if !ok {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tellLocked(at.Machine, at.Seq)
	t, ok := h.tails[at.Machine]
	if !ok || at.Seq != t.end()+1 {
		return true
	}
	t.lines, t.size = append(t.lines, ledgerLine{seq: at.Seq, text: text}), t.size+len(text)
	for t.size > tailMost {
		t.after, t.size, t.lines = t.lines[0].seq, t.size-len(t.lines[0].text), t.lines[1:]
	}
	h.tails[at.Machine] = t
	return true
}

func (h *heldLedger) drop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drops++
	h.told, h.tails = nil, nil
}

// LedgerAfter is the client's, the end of a machine's chain as held. The whole
// chain is not held, nor every machine's.
func (f *fleetDatabase) LedgerAfter(ctx context.Context, machine string, after uint64, w io.Writer) error {
	if after == 0 || machine == "" {
		return f.Client.LedgerAfter(ctx, machine, after, w)
	}
	lines, ok, drops := f.kept.ledger.past(machine, after)
	if !ok {
		var read bytes.Buffer
		if err := f.Client.LedgerAfter(ctx, machine, after, &read); err != nil {
			return err
		}
		f.kept.ledger.hold(machine, after, read.Bytes(), drops)
		_, err := w.Write(read.Bytes())
		return err
	}
	for _, l := range lines {
		if _, err := w.Write(l.text); err != nil {
			return err
		}
	}
	return nil
}
