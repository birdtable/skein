package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// watchGap is the watch's plan.Gap, a variable so that a test of what a
// later round does need not wait it out.
var watchGap = plan.Gap //nolint:gochecknoglobals // test seam: fleet_test swaps it, as park.go's waits are swapped, moved from fleetwatch.go

// atOnce is whether a round runs for e at once, not once the gap after the
// last round has passed: somebody waits on it. That is a message kept for an
// agent, whose round starts it with it; one its hook was nudged for and did
// not take, whose round pauses the agent; an agent paused for such notes,
// which a round resumes with them; and the turn's end
// of an agent asked to stand down, which a round closes. A command waits on no
// round: the Engine's worker applies it between two of them. Holds that can't
// be read leave e to the gap's end, half a minute at the most.
func (fl *crew) atOnce(ctx context.Context, e plan.Event) bool {
	switch e.What {
	case spec.LedgerSent, spec.ClockUntaken:
		return true
	case spec.LedgerParked, spec.SpoolTurnEnd, spec.SpoolTurnError:
	default:
		return false
	}
	holds, err := holdsOf(fl.Dirs, fl.Roster.Project).ReadStoppedIn(ctx)
	h, held := holds[e.Agent]
	switch {
	case err != nil || !held:
		return false
	case e.What == spec.LedgerParked: // by skein for no other's start: ParkForNotes
		return h.Reason == plan.Parked && h.By == plan.BySkein && h.For == ""
	}
	return h.For != plan.NotAsked
}
