package cmd

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// asking is the test binary's Book, each read of it counted: an ask of the
// ledger.
type asking struct {
	*ledger.Memory
	asks *atomic.Int64
}

func (a asking) Lines(d paths.Dirs, project string) ([]ledger.Line, int, error) {
	a.asks.Add(1)
	return a.Memory.Lines(d, project)
}

// A round asks for the fleet's ledger twice: once to read, which every
// reader in the round reads (the marks, the ends, the crash and live marks,
// the status report, Apply's deps), and once in its turn, to see whether a
// command applied something since. Where one did, the plan is made again
// from the turn's read, which asks nothing more.
//
// What it costs when this fails: each reader in a round asks the Engine
// for the ledger again, three to nine asks a round, each a query in
// skein-engine and a read in the worker.
func TestARoundAsksForTheLedgerTwice(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's Book for one that counts
	p := newProject(t, heldFleet(4))
	for i := range 2 {
		p.worktree(t, fmt.Sprintf("builder-%d", i))
	}
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	var asks atomic.Int64
	ledger.Use(asking{kept, &asks})
	t.Cleanup(func() { ledger.Use(kept) })
	ctx := context.Background()
	round := func(meanwhile func()) (int64, bool) {
		t.Helper()
		asks.Store(0)
		moved := false
		var code int
		fl, _, code, _ = planRound(ctx, fl, func() func() {
			meanwhile()
			return func() {}
		})
		if code != 0 {
			t.Fatalf("plan: exit %d", code)
		}
		// made again from the turn's read: the round's ledger holds the command's line
		if fl.ledger != nil && len(fl.ledger.Lines) > 0 {
			moved = fl.ledger.Lines[len(fl.ledger.Lines)-1].Reason == "a command meanwhile"
		}
		_ = fl.deps(nil) //nolint:contextcheck // Apply's deps, as the round builds them, take no context
		return asks.Load(), moved
	}
	if n, _ := round(func() {}); n != 2 {
		t.Errorf("a round with nothing applied meanwhile asked for the ledger %d times, want 2", n)
	}
	n, moved := round(func() {
		if err := ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, At: time.Now(), Agent: "builder-0", Action: ledger.Parked, Reason: "a command meanwhile"}); err != nil {
			t.Fatal(err)
		}
	})
	if !moved || n != 2 {
		t.Errorf("a round a command applied something in: asked %d times, moved %v; want 2, made again from the turn's read", n, moved)
	}
}
