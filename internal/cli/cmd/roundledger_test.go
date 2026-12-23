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

// askedBook is the test binary's Book, each read of it counted: an ask of the
// ledger.
type askedBook struct {
	*ledger.Memory
	asks *atomic.Int64
}

func (a askedBook) Lines(d paths.Dirs, project string) ([]ledger.Line, int, error) {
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
	ledger.Use(askedBook{kept, &asks})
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
		if fl.ledger != nil {
			last, _, _, err := fl.ledger.After(fl.ledger.Total - 1)
			moved = err == nil && len(last) == 1 && last[0].Reason == "a command meanwhile"
		}
		_ = fl.deps(t.Context(), nil) //nolint:contextcheck // Apply's deps, as the round builds them, take no context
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

// A round's readers read the fleet's index, which reads only the lines
// new since the round before: the first round's chain is replayed beside
// it, and the rounds after read on from there.
//
// What it costs when this fails: every reader of every round walks the
// whole ledger again, per agent, and a round's cost grows with history.
func TestARoundsReadersReadOnlyTheLinesNewSinceTheLast(t *testing.T) { //nolint:paralleltest // serial: the fleet's index is the process's
	p := newProject(t, heldFleet(4))
	p.worktree(t, "builder-0")
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	for i := range 50 {
		if err := ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, At: time.Now(), Agent: "builder-0", Action: ledger.Queued, Reason: fmt.Sprintf("history %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	round := func() {
		t.Helper()
		var code int
		fl, _, code, _ = planRound(ctx, fl, func() func() { return func() {} })
		if code != 0 {
			t.Fatalf("plan: exit %d", code)
		}
		_ = fl.deps(t.Context(), nil) //nolint:contextcheck // Apply's deps, as the round builds them, take no context
	}
	round()
	x := ledger.IndexOf(fl.Dirs, fl.Roster.Project)
	if replayed := x.Replayed(); replayed != nil {
		<-replayed
	}
	round()
	held, read := fl.ledger.Total, x.Read()
	if err := ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, At: time.Now(), Agent: "builder-1", Action: ledger.Parked, Reason: "new"}); err != nil {
		t.Fatal(err)
	}
	round()
	if _, ok := fl.folds(); !ok {
		t.Fatal("a round after the replay does not read by the index")
	}
	if got, want := x.Read()-read, int64(fl.ledger.Total-held); got != want || want == 0 {
		t.Errorf("the round read %d lines into the index, want the %d new since the round before", got, want)
	}
	if last := fl.deps(t.Context(), nil).LastQueued["builder-0"]; last != "history 49" {
		t.Errorf("Apply's deps read builder-0's last queued reason as %q from the index, want the last line's", last)
	}
}

// A command outside a round, as one the Engine's worker serves, reads the
// fleet's ledger through the process's index: once a round placed it, the
// command's readers ask only for the lines new since, never the whole
// history again.
//
// What it costs when this fails: every served park, start or stop decodes
// every line of the fleet's history, and a served command's cost grows
// with each day the fleet keeps.
func TestACommandOutsideARoundReadsOnlyTheLinesNewSinceTheIndex(t *testing.T) { //nolint:paralleltest // serial: the fleet's index is the process's
	p := newProject(t, heldFleet(4))
	p.worktree(t, "builder-0")
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	for i := range 50 {
		if err := ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, At: time.Now(), Agent: "builder-0", Action: ledger.Queued, Reason: fmt.Sprintf("history %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, code, _ := planRound(context.Background(), fl, func() func() { return func() {} }); code != 0 {
		t.Fatalf("plan: exit %d", code)
	}
	x := ledger.IndexOf(fl.Dirs, fl.Roster.Project)
	if replayed := x.Replayed(); replayed != nil {
		<-replayed
	}
	cmd, code := openFleet(envDirs(t), p.file) // a command's own crew, no round's ledger taken
	if cmd == nil {
		t.Fatal(code)
	}
	if err := ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, At: time.Now(), Agent: "builder-1", Action: ledger.Parked, Reason: "new"}); err != nil {
		t.Fatal(err)
	}
	read := x.Read()
	if _, ok := cmd.folds(); !ok {
		t.Fatal("a command outside a round does not read the ledger by the index")
	}
	if got := x.Read() - read; got != 1 {
		t.Errorf("the command read %d lines into the index, want the 1 new since the round", got)
	}
	if last := cmd.deps(t.Context(), nil).LastQueued["builder-0"]; last != "history 49" {
		t.Errorf("the command's deps read builder-0's last queued reason as %q, want the last line's", last)
	}
}
