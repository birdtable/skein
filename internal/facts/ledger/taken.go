package ledger

import "github.com/birdtable/skein/internal/kernel/paths"

// Taken is one read of a fleet's ledger, handed to every reader that needs
// it in the same span, a round, so the span asks the book once: its lines,
// how many did not parse, and why it could not be read.
type Taken struct {
	Lines []Line
	Bad   int
	Err   error
}

// TakeNow is project's ledger now, one read of the wired Book (Read).
func TakeNow(d paths.Dirs, project string) Taken {
	lines, bad, err := Read(d, project)
	return Taken{Lines: lines, Bad: bad, Err: err}
}

// Read is t as Read hands it back.
func (t Taken) Read() ([]Line, int, error) { return t.Lines, t.Bad, t.Err }
