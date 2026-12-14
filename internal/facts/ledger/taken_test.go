package ledger

import (
	"context"
	"fmt"
	"runtime"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldAfterRounds is the live heap a worker's rounds leave over a ledger
// of n lines, past what the Engine itself keeps of it: the chain read once,
// replayed into the fleet's index, then rounds, each a line recorded and the
// ledger taken from where the round before stopped.
func heldAfterRounds(t *testing.T, n int) int64 {
	t.Helper()
	f := &fakeEngine{}
	e, _ := engineBook(f)
	d := paths.Dirs{State: isolate.TempDir(t)}
	for i, l := range chainOf(n, 9, "") {
		l.Schema, l.Project, l.Machine, l.Seq, l.Hash = Schema, "acme", "box", int64(i+1), fmt.Sprintf("%x", i+1) // the ledger's hashes are lowercase hex
		f.lines = append(f.lines, l)
	}
	was := wired.Load()
	Use(e)
	t.Cleanup(func() { wired.Store(was) })
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	first := TakeNow(d, "acme")
	if _, folded := first.Folds(); first.Err != nil || first.Total != n || folded {
		t.Fatalf("the first read of %d lines: %d read (%d bad), folded %v, %v", n, first.Total, first.Bad, folded, first.Err)
	}
	<-IndexOf(d, "acme").Replayed()
	for i := range 5 {
		if err := e.Add(context.Background(), d, Line{Schema: Schema, Project: "acme", Agent: "hub", Action: Watch, At: f.lines[len(f.lines)-1].At}); err != nil {
			t.Fatal(err)
		}
		round := TakeNow(d, "acme")
		if _, folded := round.Folds(); !folded || round.Lines != nil || round.Total != n+i+1 {
			t.Fatalf("round %d at %d lines: folded %v, %d lines held, %d in all", i, n, folded, len(round.Lines), round.Total)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(f)
	return int64(after.HeapAlloc) - int64(before.HeapAlloc)
}

// A worker's rounds hold no chain: once the fleet's index has read the
// ledger, each round asks only from its last line on, and what the rounds
// leave live is the same at 1,000 lines as at 50,000, within the epic's
// 1.25: the index's answers and where the chain stands, never its lines.
//
// What it costs when this fails: the worker's live heap follows the
// ledger's history, so on a big fleet the collector works through tens of
// megabytes it never needs, every cycle, for as long as the worker runs.
func TestAWorkersRoundsHoldNoChain(t *testing.T) { //nolint:paralleltest // serial: it wires the binary's Book and reads the process's heap
	small, large := heldAfterRounds(t, 1_000), heldAfterRounds(t, 50_000)
	if float64(large) > 1.25*float64(max(small, 0))+256<<10 {
		t.Errorf("the rounds left %d bytes live at 50,000 lines and %d at 1,000: past 1.25, they hold the chain", large, small)
	}
}
