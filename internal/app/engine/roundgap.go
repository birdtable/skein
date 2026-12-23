package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// lastRound is how long the last round of fleet's loop took, false where ps
// has none.
func lastRound(ps []spec.EngineProcess, fleet string) (time.Duration, bool) {
	i := slices.IndexFunc(ps, func(p spec.EngineProcess) bool {
		return p.Role == spec.ProcessLoop && p.Fleet == fleet && len(p.Rounds) > 0
	})
	if i < 0 {
		return 0, false
	}
	rounds := ps[i].Rounds
	return time.Duration(rounds[len(rounds)-1].WallMS * float64(time.Millisecond)), true
}

// gapOf is the seconds fleet's loop waits after its last round, nil for none
// read.
func gapOf(ps []spec.EngineProcess, fleet string) *float64 {
	took, ok := lastRound(ps, fleet)
	if !ok {
		return nil
	}
	s := spec.GapAfter(spec.RoundGap, took).Round(100 * time.Millisecond).Seconds()
	return &s
}

// gapLines is the block's part on the wait between rounds: a line for each
// loop with a round, and what does not wait; none where no loop has one.
func gapLines(ps []spec.EngineProcess) []string {
	var ls []string
	for _, p := range ps {
		if gap := gapOf(ps, p.Fleet); p.Role == spec.ProcessLoop && gap != nil {
			took, _ := lastRound(ps, p.Fleet)
			ls = append(ls, fmt.Sprintf("  %-8s %.1f s, after a last round of %.1f s", p.Fleet, *gap, took.Seconds()))
		}
	}
	if ls == nil {
		return nil
	}
	return append(append([]string{"Wait between rounds"}, ls...), "  a command, a message kept for an agent and the end of a stand-down do not wait for it")
}
