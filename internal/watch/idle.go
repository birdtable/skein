package watch

import (
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/plan"
)

// PutDown is when each of project's parked or asleep agents was put down,
// from the holds' own times: none when they cannot be read, which leaves a
// lead's idle dated by its own (#3510).
func PutDown(stopped string) map[string]time.Time {
	out := map[string]time.Time{}
	holds, err := plan.ReadStopped(stopped)
	if err != nil {
		return out
	}
	for name, h := range holds {
		out[name] = h.At
	}
	return out
}

// Standing is how an agent stands down, from its status's note and state:
// parked or asleep by the plan's own notes, idle at its prompt by its state,
// "" for one that runs or has not started. since is when it took that up:
// the idle start for an idle one, put for a parked or asleep one.
func Standing(note string, st contract.State, idleSince, put time.Time) (standing string, since time.Time) {
	switch {
	case note == plan.ParkedNote:
		return "parked", put
	case note == plan.AsleepNote:
		return "asleep", put
	case st == contract.Idle:
		return string(contract.Idle), idleSince
	}
	return "", time.Time{}
}
