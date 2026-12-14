package ledger

import (
	"context"
	"runtime"
	"slices"
	"testing"
	"time"
)

// fleetLines is a big fleet's ledger: a 216 MB fleet database held 42,483
// lines of it on the machine.
const fleetLines = 45_000

// A read of the whole ledger hands back the held chain with no copy: what
// it allocates does not grow with the ledger, so 20 reads of 2,000 lines
// allocate about what 20 of 100 do.
//
// What it costs when this fails: each reader in a round (the plan, the
// observed states, the capture, a served command) copies the whole chain,
// tens of megabytes a read on a big fleet, and the worker spends its CPU in
// GC.
func TestAWholeReadCopiesNoLine(t *testing.T) { //nolint:paralleltest // serial: it reads the process's allocated bytes, which a test beside it would add to
	allocated := map[int]uint64{}
	for _, n := range []int{100, 2000} {
		e, d := sealed(t, n)
		if lines, _, err := e.Lines(d, "acme"); err != nil || len(lines) != n {
			t.Fatalf("%d lines: read %d, %v", n, len(lines), err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range 20 {
			if lines, _, err := e.Lines(d, "acme"); err != nil || len(lines) != n {
				t.Fatalf("%d lines: read %d, %v", n, len(lines), err)
			}
		}
		runtime.ReadMemStats(&after)
		allocated[n] = after.TotalAlloc - before.TotalAlloc
	}
	if allocated[2000] > 2*allocated[100]+64<<10 {
		t.Errorf("20 reads of 2,000 lines allocate %d bytes, of 100 lines %d", allocated[2000], allocated[100])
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

// BenchmarkARoundsLedgerReads is one round of a big fleet's worker: a line
// recorded, then the whole ledger read by four readers (the plan, the
// observed states, the capture and a served command), over a ledger the size
// of a 200 MB fleet database's, held since the worker's first read. "copied"
// is each read as it was, the whole chain copied for each reader; "shared"
// is each read as it is now. On the Mac: 69 MB and 16 ms a round copied,
// 57 KB and 1.8 ms shared.
func BenchmarkARoundsLedgerReads(b *testing.B) {
	for _, way := range []string{"copied", "shared"} {
		b.Run(way, func(b *testing.B) {
			e, d := sealed(b, fleetLines)
			// the worker's first read, of the whole chain, once: the rounds after it are the cost
			if _, _, err := e.Lines(d, "acme"); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := e.Add(context.Background(), d, Line{Schema: Schema, At: time.Now(), Project: "acme", Agent: "hub", Action: Watch}); err != nil {
					b.Fatal(err)
				}
				for range 4 {
					lines, _, err := e.Lines(d, "acme")
					if err != nil {
						b.Fatal(err)
					}
					if way == "copied" {
						lines = slices.Clone(lines)
					}
					if len(lines) < fleetLines {
						b.Fatalf("read %d lines", len(lines))
					}
				}
			}
		})
	}
}
