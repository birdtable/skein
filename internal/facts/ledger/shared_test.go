package ledger

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// fleetLines is a big fleet's ledger: a 216 MB fleet database held 42,483
// lines of it on the machine.
const fleetLines = 45_000

// The book holds no line of the chain between reads: once a reader lets go
// of a whole read, the live heap is what it was before it, at 100 lines as
// at 20,000, and a read past the place the last read reached allocates as
// much at either size.
//
// What it costs when this fails: the Engine's worker keeps the fleet's
// whole ledger live for as long as it runs, tens of megabytes on a big
// fleet, and the collector's work grows with the ledger's history.
func TestTheBookHoldsNoLineBetweenReads(t *testing.T) { //nolint:paralleltest // serial: it reads the process's heap, which a test beside it would add to
	held, polled := map[int]int64{}, map[int]uint64{}
	for _, n := range []int{100, 20_000} {
		e, d := sealed(t, n)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		if lines, _, err := e.Lines(d, "acme"); err != nil || len(lines) != n {
			t.Fatalf("%d lines: read %d, %v", n, len(lines), err)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		held[n] = int64(after.HeapAlloc) - int64(before.HeapAlloc)
		runtime.ReadMemStats(&before)
		for range 20 {
			if tail, total, _, err := e.LinesAfter(d, "acme", n); err != nil || total != n || len(tail) != 0 {
				t.Fatalf("%d lines: a poll read %d past %d, %v", n, len(tail), total, err)
			}
		}
		runtime.ReadMemStats(&after)
		polled[n] = after.TotalAlloc - before.TotalAlloc
		runtime.KeepAlive(e)
	}
	if held[20_000] > held[100]+256<<10 {
		t.Errorf("after a whole read the heap grew %d bytes at 20,000 lines and %d at 100: the book holds the chain", held[20_000], held[100])
	}
	if polled[20_000] > 2*polled[100]+64<<10 {
		t.Errorf("20 polls past the end allocate %d bytes at 20,000 lines, %d at 100", polled[20_000], polled[100])
	}
}

// Lines shared between readers stay each reader's own: a line a reader
// appends to what it read reaches no other reader and not the held chain,
// and a line recorded since reaches the next read and not the one before.
//
// What it costs when this fails: one reader's line, or the next round's,
// shows up in another's read, and a plan acts on a start or a stop that
// never happened.
func TestSharedLinesStayEachReadersOwn(t *testing.T) {
	t.Parallel()
	e, d := sealed(t, 3)
	first, _, err := e.Lines(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	mine := append(first, Line{Agent: "its own"})
	if err := e.Add(context.Background(), d, Line{Schema: Schema, At: time.Now(), Project: "acme", Agent: "hub", Action: Started}); err != nil {
		t.Fatal(err)
	}
	next, _, err := e.Lines(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 3 || len(next) != 4 || next[3].Agent != "hub" || mine[3].Agent != "its own" {
		t.Errorf("read before %d lines, after %d (the 4th %q), the reader's own 4th %q; want 3, 4, hub, its own",
			len(first), len(next), next[3].Agent, mine[3].Agent)
	}
	again, _, err := e.Lines(d, "acme")
	if err != nil || len(again) != 4 || again[3].Agent != "hub" {
		t.Errorf("a read after the reader's append: %d lines, %v; want 4, hub's the last", len(again), err)
	}
}

// BenchmarkARoundsLedgerAsk is one round of a big fleet's worker: a line
// recorded, then the ledger asked from where the round before stopped, over a
// ledger the size of a 200 MB fleet database's, read whole once at the
// worker's start.
func BenchmarkARoundsLedgerAsk(b *testing.B) {
	e, d := sealed(b, fleetLines)
	if _, _, err := e.Lines(d, "acme"); err != nil {
		b.Fatal(err)
	}
	n := fleetLines
	b.ReportAllocs()
	for b.Loop() {
		if err := e.Add(context.Background(), d, Line{Schema: Schema, At: time.Now(), Project: "acme", Agent: "hub", Action: Watch}); err != nil {
			b.Fatal(err)
		}
		tail, total, _, err := e.LinesAfter(d, "acme", n-1)
		if err != nil || len(tail) != 2 {
			b.Fatalf("read %d past %d of %d: %v", len(tail), n-1, total, err)
		}
		n = total
	}
}
