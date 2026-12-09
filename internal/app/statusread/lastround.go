package statusread

// When a fleet's worker last finished a round, as status says it (#4695):
// a worker hung in one shows a time that stops moving.

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Rounds reads when fleet's last round finished, the zero time when none
// has. The binary wires the Engine worker's own reader (wire_worker.go),
// beside the file's writer.
var Rounds func(state, fleet string) (time.Time, error) //nolint:gochecknoglobals // the binary's wiring, as plan.RoundWatchdog

// LastRound is when fleet's last round finished, as a stamp, "" when no
// worker has finished one here; a file that can't be read adds its line to
// unread.
func LastRound(d paths.Dirs, fleet string, unread []string) (string, []string) {
	return lastRound(Rounds, d, fleet, unread)
}

func lastRound(read func(state, fleet string) (time.Time, error), d paths.Dirs, fleet string, unread []string) (string, []string) {
	if read == nil {
		return "", append(unread, "the last round: no reader is wired")
	}
	at, err := read(d.State, fleet)
	if err != nil {
		return "", append(unread, "the last round: "+err.Error())
	}
	if at.IsZero() {
		return "", unread
	}
	return clock.Stamp(at), unread
}
