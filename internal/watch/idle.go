package watch

import (
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// Standing is how an agent stands down, from its status's note and state:
// parked or asleep by the notes of a hold, idle at its prompt by its state,
// "" for one that runs or has not started. since is when it took that up:
// the idle start for an idle one, put for a parked or asleep one.
func Standing(note string, st contract.State, idleSince, put time.Time) (standing string, since time.Time) {
	switch {
	case note == contract.ParkedNote:
		return "parked", put
	case note == contract.AsleepNote:
		return "asleep", put
	case st == contract.Idle:
		return string(contract.Idle), idleSince
	}
	return "", time.Time{}
}
