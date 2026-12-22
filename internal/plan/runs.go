package plan

import "time"

// Runs is what the ledger says of an agent's runs: Last, when its last run
// began where nothing of skein's ended it since (zero for none), and
// Unended, when each of its runs back to the last one skein ended began,
// oldest first, for the restart bound; RanOn, the account the last one's own
// line names; Relinked, the account a relink last linked it to Remote
// Control on; and UnlinkedOn, Unlinks and UnlinkWhy, the tries since that saw
// no link. It is ledger.Runs, converted.
type Runs struct {
	Last       time.Time
	Unended    []time.Time
	RanOn      string
	Relinked   string
	UnlinkedOn string
	Unlinks    int
	UnlinkWhy  string
}
