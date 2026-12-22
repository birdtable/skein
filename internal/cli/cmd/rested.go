package cmd

// A fleet's first round after the Engine stopped by itself. Nothing of any
// fleet's was alive then, no start waited and no timer was set, so the
// Engine that a person's command starts again has nothing to read until
// something moves: the fleet is read at the first event, or at the safety
// round.

import (
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// restedWhy is what a round left out for this is called.
const restedWhy = "the Engine had stopped by itself, and nothing moved since"

// rests is whether fl's first round is left to the first event, told in cost
// and to ended as a round that left nothing to do, since the Engine asks
// what the last one said before it stops again.
func (fl *crew) rests(cost *engine.Rounds) bool {
	if fl.restedAt.IsZero() {
		return false
	}
	if why := fl.movedSince(fl.restedAt); why != "" {
		fl.out().Info("the Engine stopped by itself at %s; the fleet is read: %s", clock.Stamp(fl.restedAt), why)
		return false
	}
	cost.Start(restedWhy).End()
	tellEnded(fl.ended, fl.Now(), restedWhy, "", nil)
	fl.out().Info("%s: the fleet is not read until something does", restedWhy)
	return true
}

// tellEnded tells ended, nil for nobody, of a round that why woke and that
// ended at at: what it left waiting, and err where it failed.
func tellEnded(ended func(spec.EngineRound), at time.Time, why, waits string, err error) {
	if ended == nil {
		return
	}
	r := spec.EngineRound{At: at.UTC(), Why: why, Waits: waits}
	if err != nil {
		r.Failed = err.Error()
	}
	ended(r)
}

// movedSince is what moved of fl since at, "" for nothing: its config, its
// ledger or its sessions, and one of them that can't be read. The Engine's
// line of the time it was down is no move: it is written at each start.
func (fl *crew) movedSince(at time.Time) string {
	project := fl.Roster.Project
	tree := fl.treePrint()
	if tree == nil {
		return "its config has no print"
	}
	if path, moved := tree.After(at); moved {
		return "changed: " + path
	}
	picked, bad, err := ledger.ReadPick(fl.Dirs, project, spec.LedgerPick{Since: at})
	switch {
	case err != nil:
		return "its ledger was not read: " + err.Error()
	case bad > 0:
		return "a line of its ledger does not read"
	}
	picked = slices.DeleteFunc(picked, func(l ledger.Line) bool { return l.Action == ledger.Gap })
	lines := make([]spec.LedgerLine, len(picked))
	for i, l := range picked {
		lines[i] = l.Spec()
	}
	src, err := spec.WiredEvents(fl.Dirs.State)
	if err != nil {
		return "its events were not read: " + err.Error()
	}
	read, err := src.Between(project, at, fl.Now())
	switch {
	case err != nil:
		return "its events were not read: " + err.Error()
	case len(read.Unread) > 0:
		return "its events were not read: " + read.Unread[0]
	}
	return plan.MovedAfter(at, lines, read.Events)
}
