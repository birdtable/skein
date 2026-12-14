package cmd

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// pasting is the test binary's Book with each ask counted outside the
// worker: a read of every line (whole) and an ask past a place (past).
type pasting struct {
	*ledger.Memory
	worker      *atomic.Bool
	whole, past *atomic.Int64
}

func (a pasting) Lines(d paths.Dirs, project string) ([]ledger.Line, int, error) {
	if !a.worker.Load() {
		a.whole.Add(1)
	}
	return a.Memory.Lines(d, project)
}

func (a pasting) LinesPast(d paths.Dirs, project string, after int) ([]ledger.Line, int, int, error) {
	a.past.Add(1)
	lines, bad, err := a.Memory.Lines(d, project)
	if err != nil || after > len(lines) {
		return nil, 0, bad, err
	}
	return lines[max(after, 0):], len(lines), bad, nil
}

// An up the Engine's worker applies is planned from the world the worker's
// last round kept, with the ledger's answers that round read: the asker
// asks the ledger only whether it moved past that round, never for its
// every line, and the worker applies the up.
//
// What it costs when this fails: every up a person or an agent runs reads
// the fleet's whole ledger from the Engine in its own process, before the
// worker reads the fleet again to apply it.
func TestAServedUpAsksTheLedgerNothingWhole(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, the binary's Book and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	var worker atomic.Bool
	var whole, past atomic.Int64
	t.Cleanup(derived.Register()) // where the worker keeps its world, as cmd/skein wires it
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	ledger.Use(pasting{kept, &worker, &whole, &past})
	t.Cleanup(func() { ledger.Use(kept) })
	ctx := context.Background()

	// the worker's round, which keeps the world it read
	worker.Store(true)
	opened, code := openFleet(envDirs(t), p.file)
	if opened == nil {
		t.Fatal(code)
	}
	opened.AsRound()
	fl, _, code, release := planRound(ctx, opened, func() func() { return func() {} })
	if code != 0 {
		t.Fatalf("the round: exit %d", code)
	}
	release()
	worker.Store(false)
	if _, err := loop.Kept(fl.Dirs, fl.Roster.Project); err != nil {
		t.Fatalf("the round kept no world (%s): %v", fl.NotWhole(fl.Mark), err)
	}

	door := &fakeDoor{upAt: 1}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		worker.Store(true)
		defer worker.Store(false)
		return doCommand(ctx, p.file, c), true
	}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d, starts %v\n%s", code, p.starts(), out)
	}
	if !strings.Contains(out, "as the Engine's worker read it") {
		t.Errorf("up did not plan from the world the worker kept:\n%s", out)
	}
	if n := whole.Load(); n != 0 || past.Load() == 0 {
		t.Errorf("the asker read the whole ledger %d times and asked past the kept place %d times; want none whole\n%s", n, past.Load(), out)
	}
}
