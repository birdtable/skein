package plan

import (
	"math"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A watch's round reads the world and plans before it takes the round
// lock, as that read asks the launchers, the forge and the process table
// and takes seconds, and send and park wait on the lock.

// A Mark is where what another command writes when it applies stood at that
// read: the ledger, where every start, stop and park logs its line (R1).
// Under the lock, a mark that moved sends the round
// to read again.
type Mark struct {
	ledger Ledger
	at     where
}

// MarkNow is where read, the ledger, stands now: asked past its end, as
// no line of it is wanted, only how many there are.
func MarkNow(read Ledger) Mark {
	_, total, bad, err := read(math.MaxInt)
	if err != nil {
		return Mark{ledger: read, at: where{err: err}}
	}
	return Mark{ledger: read, at: where{lines: total, bad: bad}}
}

// Moved says another command applied something since the mark: a line in
// the ledger past it that is not a watch's own, a ledger cut short, a line
// that does not read, or a ledger that cannot be read.
func (m Mark) Moved() bool {
	now, moved := since(m.ledger, m.at)
	return moved || now.err != nil || m.at.err != nil
}

// MovedIn is Moved read from now, a read of the ledger made since the mark,
// so the check asks the ledger nothing of its own.
func (m Mark) MovedIn(now Ledger) bool {
	at, moved := since(now, m.at)
	return moved || at.err != nil || m.at.err != nil
}

// Taken is whether m was taken, by MarkNow.
func (m Mark) Taken() bool { return m.ledger != nil }

// Lines is how far the ledger had got at the mark: its lines and those that
// did not parse; ok is false where it was not read.
func (m Mark) Lines() (lines, bad int, ok bool) {
	return m.at.lines, m.at.bad, m.at.err == nil
}

// MovedSince is Moved for a mark kept as its Lines: whether another command
// applied something since the ledger read had lines and bad lines, or the
// ledger can't be read now. A note's line is no such thing: it moves an
// inbox, which a command that plans from a kept world reads again, and no
// answer of the log's. A send writes one before it plans, so counted as a
// move it sent every send that posted to read the fleet live.
func MovedSince(read Ledger, lines, bad int) bool {
	now, moved := sinceBut(read, where{lines: lines, bad: bad}, func(action string) bool {
		return action == spec.LedgerWatch || spec.LedgerNotes(action)
	})
	return moved || now.err != nil
}
