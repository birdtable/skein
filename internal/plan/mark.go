package plan

import (
	"encoding/json"
	"slices"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// A watch's round reads the world and plans before it takes the round
// lock, as that read asks the launchers, the forge and the process table
// and takes seconds, and send and park wait on the lock (#3587).

// A Mark is where the files another command writes when it applies stood
// at that read: runs.jsonl's end, where every start, stop and park logs its
// line (R1), and the files of holds. Under the lock, a mark that moved
// sends the round to read again.
type Mark struct {
	runs  string
	off   int64
	paths []string
	was   []stat
}

// MarkNow is where runs, the ledger, and paths stand now.
func MarkNow(runs string, paths ...string) Mark {
	return Mark{runs: runs, off: size(runs), paths: paths, was: stats(paths)}
}

// Moved says another command applied something since the mark: a line in
// the ledger past it that is not a watch's own, a ledger cut short, a line
// that does not read, or a change of one of the paths.
func (m Mark) Moved() bool {
	now := size(m.runs)
	if now < m.off {
		return true
	}
	if now > m.off {
		lines, _ := newLines(m.runs, m.off, now)
		for _, l := range lines {
			var line ledger.Line
			if json.Unmarshal(l, &line) != nil || line.Action != ledger.Watch {
				return true
			}
		}
	}
	return !slices.Equal(stats(m.paths), m.was)
}
