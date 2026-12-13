package cmd

// The rounds' read of the CI runs agents wait on (skein wait), whose ends
// they tell each waiter. No open pull request is swept: a repo nobody waits
// on is never read.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// waitEvery is the least time between two reads of the forge (watch.WaitReads).
var waitEvery = 3 * time.Minute //nolint:gochecknoglobals // test seam: a test of a later read need not wait it out

// waitForge is the forge the waited runs are read through (watch.WiredForge).
var waitForge = watch.WiredForge //nolint:gochecknoglobals // test seam: a test hands in a stand-in forge

// waitWatch is one worker's reads of the waited runs, waitEvery apart.
type waitWatch struct{ reads *watch.WaitReads }

func newWaitWatch() *waitWatch { return &waitWatch{reads: &watch.WaitReads{Every: waitEvery}} }

// round is this round's findings for the waits, which watch.Round tells once
// each, and prints what the reads say, once.
func (c *waitWatch) round(ctx context.Context, fl *crew) []watch.Finding {
	found, line, warn := c.reads.Round(ctx, waitForge(), fl.Roster.Project, engineKept(fl.Dirs.State), fl.Now())
	switch {
	case warn:
		ui.Warn("%s", line)
	case line != "":
		con.Info("%s", line)
	}
	return found
}
