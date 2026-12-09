package prune

import (
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/plan"
)

// Waits is when each of a fleet's starts began to wait on the disk floor,
// by agent, as its worker saw them queued round after round (#4697): the
// memory that keeps one wait from asking for a prune every round.
type Waits map[string]time.Time

// Round keeps the agents p queues on the disk floor, each at the round it
// was first seen queued there, now for one new to it, forgets the rest, and
// returns when the latest of them began to wait: zero where none waits.
func (w Waits) Round(p plan.Plan, now time.Time) time.Time {
	seen := map[string]bool{}
	for _, a := range p.Actions {
		if a.Do != plan.Queued || a.Guard != guard.NameDisk {
			continue
		}
		seen[a.Agent] = true
		if _, ok := w[a.Agent]; !ok {
			w[a.Agent] = now
		}
	}
	var latest time.Time
	for a, at := range w {
		if !seen[a] {
			delete(w, a)
			continue
		}
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}
