package statusread

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Failing is a fleet's rounds failing one after another, as the worker told
// the Engine: how many of its last rounds failed in a row, the end of the
// first of them, and the last one's reason.
type Failing struct {
	Rounds int       `json:"rounds"`
	Since  time.Time `json:"since"`
	Reason string    `json:"reason"`
}

// FailingOf is the failing run at the end of rounds, oldest first as the
// worker keeps them: nil where the last round ran.
func FailingOf(rounds []spec.EngineRound) *Failing {
	var f *Failing
	for i := len(rounds) - 1; i >= 0 && rounds[i].Failed != ""; i-- {
		if f == nil {
			f = &Failing{Reason: rounds[i].Failed}
		}
		f.Rounds++
		f.Since = rounds[i].At
	}
	return f
}

// FailingLine is the worker's failing rounds as status says them, none
// where its last round ran: "the fleet's rounds fail: the last 3, since
// 2026-12-15T14:02:00Z: nothing can be planned: ...". A worker keeps only
// its last rounds, so a run as long as them is "at least".
func (w Worker) FailingLine(kept int) []string {
	f := w.Failing
	if f == nil {
		return nil
	}
	n := fmt.Sprintf("the last %d", f.Rounds)
	switch {
	case f.Rounds == 1:
		n = "the last one"
	case f.Rounds >= kept:
		n = fmt.Sprintf("at least the last %d", f.Rounds)
	}
	return []string{fmt.Sprintf("the fleet's rounds fail: %s, since %s: %s", n, clock.Stamp(f.Since), f.Reason)}
}
