//go:build cgo

package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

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

	// Two machines' chains, each longer than one batch.
	const each = 5 * joinedBatch
	tx, err := w.s.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, machine := range []string{"box", "crate"} {
		prev := ledger.Genesis
		for i := range each {
			l, err := ledger.Seal(prev, ledger.Line{
				Schema: ledger.Schema, Project: "acme", Agent: "builder-2", Action: "started",
				Reason: strings.Repeat(fmt.Sprintf("%s-%d ", machine, i), 250), Machine: machine, Seq: int64(i + 1),
			})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(l)
			if err != nil {
				t.Fatal(err)
			}
			var h spec.Head
			if err := appendWrite(b, &h)(t.Context(), tx); err != nil {
				t.Fatal(err)
			}
			prev = h.Hash
			want = append(want, h.Hash)
			if len(want)%200 == 0 { // a commit holds its rows in memory too
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
				if tx, err = w.s.db.BeginTx(t.Context(), nil); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		machine string
		after   uint64
		want    []string
	}{
		{"", 0, want},
		{"box", 0, want[:each]},
		{"crate", joinedBatch - 1, want[each+joinedBatch-1:]},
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

	// A pick over the same batches holds its bound, though it reads every
	// payload to keep the unreadable ones: these are all readable.
	var none bytes.Buffer
	if err := w.LedgerPicked(t.Context(), "box", spec.LedgerPick{Actions: []string{"no line's action"}}, &none); err != nil {
		t.Fatalf("a pick: %.200s", err)
	}
	if none.Len() != 0 {
		t.Fatalf("a pick of no line's action: %d bytes of lines", none.Len())
	}
}
