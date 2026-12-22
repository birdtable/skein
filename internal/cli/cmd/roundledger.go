package cmd

import (
	"context"
	"sync"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// planRound is a round's plan: the fleet read again, the ledger taken once
// (takeLedger), the plan made before the turn (turn takes it and returns its
// release), and made again in it only where a command applied something
// since the mark, from the turn's own read. Every reader in the round reads
// the round's ledger, so a round asks for it twice: once to read, once in
// the turn. It returns the fleet as the plan read it.
func planRound(ctx context.Context, fl *crew, turn func() (release func())) (*crew, plan.Plan, int, func()) {
	fl = reread(fl) //nolint:contextcheck // reread takes no context: the roster's read bounds its own, as the watch's round always called it
	fl.takeLedger()
	p, code := planFor(ctx, fl)
	release := turn()
	if code != 0 {
		return fl, p, code, release
	}
	if now, moved := fl.movedInTurn(); moved {
		fl = reread(fl) //nolint:contextcheck // as above
		fl.ledger = &now
		p, code = planFor(ctx, fl)
	}
	return fl, p, code, release
}

// takeLedger is the round's one read of the fleet's ledger: every reader in
// the round reads it (readLedger), and the round's mark is taken at it,
// asking nothing more.
func (fl *crew) takeLedger() {
	t := ledger.TakeNow(fl.Dirs, fl.Roster.Project)
	fl.ledger = &t
	fl.Mark = plan.MarkNow(held(t))
}

// movedInTurn is the turn's check, its one read of the ledger: whether a
// command applied something since the round's mark. Where one did, that
// read is the round's ledger from then on, which the plan made again reads.
func (fl *crew) movedInTurn() (ledger.Taken, bool) {
	t := ledger.TakeNow(fl.Dirs, fl.Roster.Project)
	return t, fl.Mark.MovedIn(held(t))
}

// ledgerOnce has the fleet's read that follows, until end, ask for the
// ledger once, on the first ask: whether it moved past a kept world, and
// each reader of the log after that, read the one answer. Each asked for its
// own, five asks a send. past is that answer as the first of them asks it.
// It asks past the place alone, as before, where this process's index has
// read nothing, so a world that kept no index is still judged without the
// whole chain, and where the place is before what the one read holds. A
// round, which took its ledger, reads that.
func (fl *crew) ledgerOnce() (past plan.Ledger, end func()) {
	d, project := fl.Dirs, fl.Roster.Project
	alone := plan.LedgerPastOf(d, project)
	if fl.ledger != nil {
		return alone, func() {}
	}
	fl.once = sync.OnceValue(func() ledger.Taken { return ledger.TakeNow(d, project) })
	return func(after int) ([]spec.LedgerLine, int, int, error) {
		if !ledger.IndexOf(d, project).ReadNone() {
			if lines, total, bad, err := held(fl.once())(after); err == nil {
				return lines, total, bad, nil
			}
		}
		return alone(after)
	}, func() { fl.once = nil }
}

// taken is the ledger the round took, or the command's one read of it
// (ledgerOnce); nil where neither is.
func (fl *crew) taken() *ledger.Taken {
	if fl.ledger == nil && fl.once != nil {
		t := fl.once()
		return &t
	}
	return fl.ledger
}

// readLedger is the ledger the round or the command's read took, else a
// read of it: a command outside both asks for its own.
func (fl *crew) readLedger() ([]ledger.Line, int, error) {
	if t := fl.taken(); t != nil {
		return t.Read()
	}
	return ledger.Read(fl.Dirs, fl.Roster.Project)
}

// folds is the fleet's index where it answers for the ledger: the round's
// or the command's read's, where one took it, else the ledger now, brought on through this
// process's index of it (ledger.TakeNow), which asks only for the lines
// past its last read. A command outside a round, as one the Engine's
// worker serves, reads the history its rounds have not, never all of it
// again; only where the index answers for none, a first read or
// another chain, does its reader walk the lines (readLedger).
func (fl *crew) folds() (*ledger.Index, bool) {
	if t := fl.taken(); t != nil {
		return t.Folds()
	}
	t := ledger.TakeNow(fl.Dirs, fl.Roster.Project)
	return t.Folds()
}

// held is t as a plan.Ledger, read from what t holds and asking nothing.
func held(t ledger.Taken) plan.Ledger {
	return func(after int) ([]spec.LedgerLine, int, int, error) {
		lines, total, bad, err := t.After(max(after, 0))
		if err != nil {
			return nil, 0, bad, err
		}
		var tail []spec.LedgerLine
		for _, l := range lines {
			tail = append(tail, l.Spec())
		}
		return tail, total, bad, nil
	}
}
