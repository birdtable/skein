package plan

import "slices"

// A watch's round reads the world and plans before it takes the round
// lock, as that read asks the launchers, the forge and the process table
// and takes seconds, and send and park wait on the lock (#3587).

// A Mark is where what another command writes when it applies stood at that
// read: the ledger, where every start, stop and park logs its line (R1),
// and the files of holds. Under the lock, a mark that moved sends the round
// to read again.
type Mark struct {
	ledger Ledger
	at     where
	paths  []string
	was    []stat
}

// MarkNow is where read, the ledger, and paths stand now.
func MarkNow(read Ledger, paths ...string) Mark {
	at, _ := since(read, where{})
	return Mark{ledger: read, at: at, paths: paths, was: stats(paths)}
}

// Moved says another command applied something since the mark: a line in
// the ledger past it that is not a watch's own, a ledger cut short, a line
// that does not read, a ledger that cannot be read, or a change of one of
// the paths.
func (m Mark) Moved() bool {
	now, moved := since(m.ledger, m.at)
	return moved || now.err != nil || m.at.err != nil || !slices.Equal(stats(m.paths), m.was)
}
