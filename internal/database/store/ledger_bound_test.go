//go:build cgo

package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A ledger whose payloads together pass the database's memory bound reads
// whole: joined and sorted in one query it was refused, "at its memory
// bound", so a long fleet's ledger could no longer be read at all.
func TestAWholeLedgerReadStaysUnderTheMemoryBound(t *testing.T) {
	t.Parallel()
	w, err := OpenFleetWriterOn(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme", spec.DatabaseShare{Threads: 2, Memory: 32 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })

	// Two machines' chains, each longer than one batch, made in the database
	// itself: sealed and appended a line at a time from Go, the race detector
	// took the test past its member's limit. The read checks no chain, so a
	// line's hash is any 32 bytes of its own.
	const boxLines, crateLines = 2*joinedBatch + 100, joinedBatch + 100
	var want []string
	for _, m := range []struct {
		machine string
		lines   int
	}{{"box", boxLines}, {"crate", crateLines}} {
		for _, q := range []string{
			`CREATE OR REPLACE TEMP TABLE made AS SELECT i, ?::VARCHAR AS machine, repeat(? || '-' || i || ' ', 350) AS reason FROM range(1, ?) t(i)`,
			`CREATE OR REPLACE TEMP TABLE kept AS SELECT *, encode('{"action":"started","machine":"' || machine || '","reason":"' || reason || '","schema":2,"seq":' || i || '}') AS bytes FROM made`,
			`INSERT INTO content (digest, bytes) SELECT sha256(bytes), bytes FROM kept`,
			`INSERT INTO ledger (machine, seq, "at", action, class, reason, payload_digest, prev_hash, hash)` +
				` SELECT machine, i, now(), 'started', 'full', reason, unhex(sha256(bytes)), unhex(sha256('prev')), unhex(sha256(machine || '-' || i)) FROM kept`,
		} {
			var args []any
			if strings.Contains(q, "?") {
				args = []any{m.machine, m.machine, m.lines + 1}
			}
			if _, err := w.s.db.ExecContext(t.Context(), q, args...); err != nil {
				t.Fatal(err)
			}
		}
		for i := range m.lines {
			want = append(want, fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%s-%d", m.machine, i+1))))
		}
	}

	for _, c := range []struct {
		machine string
		after   uint64
		want    []string
	}{
		{"", 0, want},
		{"box", 0, want[:boxLines]},
		{"crate", joinedBatch - 1, want[boxLines+joinedBatch-1:]},
	} {
		var out bytes.Buffer
		if err := w.LedgerAfter(t.Context(), c.machine, c.after, &out); err != nil {
			t.Fatalf("machine %q after %d: %.200s", c.machine, c.after, err)
		}
		var got []string
		for one := range bytes.Lines(out.Bytes()) {
			var l ledger.Line
			if err := json.Unmarshal(one, &l); err != nil {
				t.Fatal(err)
			}
			if l.Reason == "" {
				t.Fatalf("machine %q: line %d came without its payload", c.machine, l.Seq)
			}
			got = append(got, l.Hash)
		}
		if !slices.Equal(got, c.want) {
			t.Fatalf("machine %q after %d: %d lines, want %d in machine and seq order", c.machine, c.after, len(got), len(c.want))
		}
	}

	// A pick over the same batches holds its bound, though with a time it
	// reads every payload since, to keep the unreadable ones: these are all
	// readable.
	var none bytes.Buffer
	if err := w.LedgerPicked(t.Context(), "box", spec.LedgerPick{Since: time.Unix(0, 0), Actions: []string{"no line's action"}}, &none); err != nil {
		t.Fatalf("a pick: %.200s", err)
	}
	if none.Len() != 0 {
		t.Fatalf("a pick of no line's action: %d bytes of lines", none.Len())
	}
}
