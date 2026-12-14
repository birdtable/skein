package ledger

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Taken is one read of a fleet's ledger, handed to every reader that needs
// it in the same span, a round, so the span asks the book once. Where the
// fleet's Index answers for the ledger (Folds), the read asked only from
// the index's last line on, and t holds only the lines past it: no reader
// of the span needs any before, and no process holds the chain between
// spans. Otherwise, a first read or another chain, Lines is the whole chain,
// held for the span alone while the index replays it beside.
type Taken struct {
	// Lines is the whole chain where the index does not answer for it,
	// else none.
	Lines []Line
	// Total is how many lines the chain holds, Bad how many did not read,
	// and Err why it could not be read.
	Total int
	Bad   int
	Err   error

	tail   []Line // the lines past the first from, where the index answers
	from   int
	index  *Index
	folded bool
}

// TakeNow is project's ledger now, with the fleet's Index brought to it:
// asked from the index's last line on where it has one, else read whole
// (Read) and replayed.
func TakeNow(d paths.Dirs, project string) Taken {
	x := IndexOf(d, project)
	if n, ok := x.placed(); ok {
		tail, total, bad, err := ReadAfter(d, project, n-1)
		if err != nil {
			return Taken{Bad: bad, Err: err}
		}
		if bad == 0 && x.FeedPast(tail, total) {
			return Taken{Total: total, tail: tail[1:], from: n, index: x, folded: true}
		}
	}
	lines, bad, err := Read(d, project)
	t := Taken{Lines: lines, Total: len(lines), Bad: bad, Err: err}
	if err == nil {
		t.index = x
		t.folded = x.Feed(lines)
		if t.folded {
			t.tail, t.Lines = lines, nil
		}
	}
	return t
}

// Folds is the fleet's Index, brought to t, and whether it answers for it:
// false while it replays another chain, and for a ledger not read, when a
// reader walks t's Lines as before.
func (t Taken) Folds() (*Index, bool) { return t.index, t.folded }

// Read is t as Read hands it back: its Lines, none where the index answers.
func (t Taken) Read() ([]Line, int, error) { return t.Lines, t.Bad, t.Err }

// After is t's lines past its first after, and how many it holds in all, as
// ReadAfter hands them: an after before the lines t holds is an error, since
// t holds none of them.
func (t Taken) After(after int) (tail []Line, total, bad int, err error) {
	if t.Err != nil {
		return nil, 0, t.Bad, t.Err
	}
	held, from := t.Lines, 0
	if t.folded {
		held, from = t.tail, t.from
	}
	if after < from {
		return nil, 0, t.Bad, fmt.Errorf("this read holds the ledger's lines past its first %d, not past %d", from, after)
	}
	return held[min(after-from, len(held)):], t.Total, t.Bad, nil
}
