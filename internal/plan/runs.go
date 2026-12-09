package plan

import (
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// Runs is what the ledger says of an agent's runs: Last, when its last run
// began where nothing of skein's ended it since (zero for none), and
// Unended, when each of its runs back to the last one skein ended began,
// oldest first, for the restart bound.
type Runs struct {
	Last    time.Time
	Unended []time.Time
}

// RunsOf is agent's Runs in lines.
func RunsOf(lines []ledger.Line, agent string) Runs {
	return Runs{Last: ledger.LastRan(lines, agent), Unended: ledger.Unended(lines, agent)}
}
