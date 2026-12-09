package plan

import "time"

// Runs is what the ledger says of an agent's runs: Last, when its last run
// began where nothing of skein's ended it since (zero for none), and
// Unended, when each of its runs back to the last one skein ended began,
// oldest first, for the restart bound. It is ledger.Runs, converted.
type Runs struct {
	Last    time.Time
	Unended []time.Time
}
