package spec

import "time"

// RoundGap is the least time between a round's end and the next one a trigger
// starts, after a round that took little.
const RoundGap = 5 * time.Second

const (
	gapRounds = 2 // a gap is this many times as long as the round before it
	gapMost   = 6 // and this many of the least gaps at the most
)

// GapAfter is how long a fleet's loop waits after a round that took took,
// where least is its least gap: twice as long as the round, so a big fleet's
// rounds take a third of the time at the most, and six times least at the
// most, half a minute after RoundGap.
func GapAfter(least, took time.Duration) time.Duration {
	return max(least, min(gapRounds*took, gapMost*least))
}
