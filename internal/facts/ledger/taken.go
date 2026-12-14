package ledger

import "github.com/birdtable/skein/internal/kernel/paths"

// Taken is one read of a fleet's ledger, handed to every reader that needs
// it in the same span, a round, so the span asks the book once: its lines,
// how many did not parse, and why it could not be read.
type Taken struct {
	Lines []Line
	Bad   int
	Err   error

	index  *Index
	folded bool
}

// TakeNow is project's ledger now, one read of the wired Book (Read), with
// the fleet's Index brought to it (Folds).
func TakeNow(d paths.Dirs, project string) Taken {
	lines, bad, err := Read(d, project)
	t := Taken{Lines: lines, Bad: bad, Err: err}
	if err == nil {
		t.index = IndexOf(d, project)
		t.folded = t.index.Feed(lines)
	}
	return t
}

// Folds is the fleet's Index, brought to t's lines, and whether it answers
// for them: false while it replays another chain, and for a ledger not read,
// when a reader walks t's lines as before.
func (t Taken) Folds() (*Index, bool) { return t.index, t.folded }

// Read is t as Read hands it back.
func (t Taken) Read() ([]Line, int, error) { return t.Lines, t.Bad, t.Err }
