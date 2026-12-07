package cmd

// The watch's read of the CI runs on the roster's open pull requests, whose
// ends it tells the agent that pushed each and its lead (#4209), and (#3591) of waits.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/waitfor"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// ciEvery is the least time between two reads of the forge (watch.CIReads).
var ciEvery = 3 * time.Minute //nolint:gochecknoglobals // test seam: a test of a later read need not wait it out

// ciForge is the forge the CI runs are read through (watch.WiredForge).
var ciForge = watch.WiredForge //nolint:gochecknoglobals // test seam: a test hands in a stand-in forge

// ciWatch is one watch's reads of the CI runs, ciEvery apart.
type ciWatch struct{ reads *watch.CIReads }

func newCIWatch() *ciWatch { return &ciWatch{reads: &watch.CIReads{Every: ciEvery}} }

// round is this round's CI findings, which watch.Round tells once each, and
// prints what the reads say, once.
func (c *ciWatch) round(ctx context.Context, fl *crew) []watch.Finding {
	found, line, warn := c.reads.Round(ctx, ciForge(), fl.Roster, watch.FolderBranch(fl.Dirs, fl.Roster, GitRead), waitfor.RecordUnder(fl.Dirs), fl.Now())
	switch {
	case warn:
		ui.Warn("%s", line)
	case line != "":
		con.Info("%s", line)
	}
	return found
}
