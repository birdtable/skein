package cmd

// How long send and park wait for the round lock (#3862). At the machine
// cap a watch's round holds it past a minute, and both verbs waited it out
// before they said what they knew at once.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
)

// parkLock is how long a park waits for the round lock, 5 s or parkWithin
// if that is shorter: a round that ends within it lets the park through,
// and one that runs on is named in the refusal, well inside the 10 s a
// park may take.
func parkLock() time.Duration { return min(parkWithin, 5*time.Second) }

// tryRound is the round lock while it is free, else false at once and who
// holds it. A send's note is in the inbox before it asks, and the round that
// holds the lock delivers it, so a send waits for nothing.
func tryRound(ctx context.Context, d paths.Dirs, project string) (*plan.WatchLock, plan.Rounding, bool) {
	return roundLock(ctx, d, project, 0)
}
