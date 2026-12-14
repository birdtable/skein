package cmd

import (
	"context"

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

// readLedger is the round's ledger where the round took one, else a read of
// it: a command outside a round asks for its own.
func (fl *crew) readLedger() ([]ledger.Line, int, error) {
	if fl.ledger != nil {
		return fl.ledger.Read()
	}
	return ledger.Read(fl.Dirs, fl.Roster.Project)
}

// folds is the fleet's index where the round took its ledger and the index
// answers for it.
func (fl *crew) folds() (*ledger.Index, bool) {
	if fl.ledger == nil {
		return nil, false
	}
	return fl.ledger.Folds()
}

// held is t as a plan.Ledger, read from what t holds and asking nothing.
func held(t ledger.Taken) plan.Ledger {
	return func(after int) ([]spec.LedgerLine, int, int, error) {
		if t.Err != nil {
			return nil, 0, t.Bad, t.Err
		}
		var tail []spec.LedgerLine
		for _, l := range t.Lines[min(max(after, 0), len(t.Lines)):] {
			tail = append(tail, l.Spec())
		}
		return tail, len(t.Lines), t.Bad, nil
	}
}
