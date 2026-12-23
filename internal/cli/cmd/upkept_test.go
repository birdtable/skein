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
// worker: a read of every line (whole) and an ask past a place (past),
// alone or by a process that read the chain before, as the Engine's book
// answers both.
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

func (a pasting) LinesAfter(d paths.Dirs, project string, after int) ([]ledger.Line, int, int, error) {
	return a.LinesPast(d, project, after)
}

func (a pasting) LinesPast(d paths.Dirs, project string, after int) ([]ledger.Line, int, int, error) {
	a.past.Add(1)
	lines, bad, err := a.Memory.Lines(d, project)
	if err != nil || after > len(lines) {
		return nil, 0, bad, err
	}
	return lines[max(after, 0):], len(lines), bad, nil
}

// keptRound is the Engine's worker's rounds over p, a fleet with some
// history, until one keeps its index of the ledger with the world it read
// (the first replays the chain beside it), their ledger's asks not counted;
// then this process's index of the ledger is forgotten, so what runs next
// starts as a command's own process does, with only what the worker kept.
func keptRound(t *testing.T, p *project, worker *atomic.Bool) {
	t.Helper()
	ctx := context.Background()
	worker.Store(true)
	defer worker.Store(false)
	for range 20 {
		if err := ledger.Append(envDirs(t), ledger.Line{Project: "acme", Action: ledger.Watch, Reason: "a round"}); err != nil {
			t.Fatal(err)
		}
	}
	var fl *crew
	for range 2 {
		opened, code := openFleet(envDirs(t), p.file)
		if opened == nil {
			t.Fatal(code)
		}
		opened.AsRound()
		var release func()
		fl, _, code, release = planRound(ctx, opened, func() func() { return func() {} })
		if code != 0 {
			t.Fatalf("the round: exit %d", code)
		}
		release()
		if r := ledger.IndexOf(fl.Dirs, fl.Roster.Project).Replayed(); r != nil {
			<-r
		}
	}
	s, err := loop.Kept(fl.Dirs, fl.Roster.Project)
	if err != nil {
		t.Fatalf("the round kept no world (%s): %v", fl.NotWhole(fl.Mark), err)
	}
	if s.Index == nil {
		t.Fatal("the round kept no index of the ledger")
	}
	ledger.Forget(fl.Dirs, fl.Roster.Project)
}

// An up the Engine's worker applies is planned from the world the worker's
// last round kept, with the ledger's answers that round read and its index
// of the ledger: the asker, a process of its own, asks the ledger only past
// that round, never for its every line, and the worker applies the up.
//
// What it costs when this fails: every up a person or an agent runs reads
// the fleet's whole ledger from the Engine in its own process, twice while
// its own index replays it, before the worker reads the fleet again to
// apply it; e2e's budget run had up's cost grow 6.5 times from 1 to 21
// days of history.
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
	keptRound(t, p, &worker)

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

// A dry run's up reads the fleet live, as a person asked to see it, and
// its ledger past the place the Engine's worker kept: its own process's
// index starts from the worker's, so it never asks for every line.
//
// What it costs when this fails: each skein fleet start a person runs to see the
// plan asks the Engine for the fleet's whole history, twice while its index
// replays it, and its cost grows with every day the fleet keeps.
func TestADryRunUpAsksTheLedgerNothingWhole(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's Book and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	var worker atomic.Bool
	var whole, past atomic.Int64
	t.Cleanup(derived.Register())
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	ledger.Use(pasting{kept, &worker, &whole, &past})
	t.Cleanup(func() { ledger.Use(kept) })
	dryRun(t, false)
	keptRound(t, p, &worker)
	dryRun(t, true)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "dry run") {
		t.Fatalf("up's dry run: exit %d\n%s", code, out)
	}
	if n := whole.Load(); n != 0 {
		t.Errorf("the dry run read the whole ledger %d times; want none, its index started from the worker's\n%s", n, out)
	}
}
