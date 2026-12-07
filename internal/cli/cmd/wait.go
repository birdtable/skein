package cmd

// wait: an agent asks to be told once when a CI run it does not push a pull
// request for ends, a tag's release run or a branch's (#3591). The watch
// (watch.Waits) reads the forge and posts the note to the agent's inbox.

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/app/waitfor"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// WaitOptions are wait's arguments: Repo is owner/name, On a run's id (all
// digits) or a branch or tag, and For how long the wait lasts.
type WaitOptions struct {
	File, Repo, On string
	For            time.Duration
}

// Wait records the calling agent's wait (waitfor.Record).
func Wait(o WaitOptions) int {
	fl, code := startFleet(o.File)
	if fl == nil {
		return code
	}
	said, err := waitfor.Record(context.Background(), //nolint:forbidigo // the command has no context of its own, as on main (#3455)
		watch.WiredForge(), engineKept(fl.Dirs.State), fl.Roster,
		waitfor.Ask{Agent: caller(), Repo: o.Repo, On: o.On, For: o.For, Now: fleetNow()}, con.DryRun())
	switch {
	case errors.Is(err, waitfor.ErrUsage):
		return ending.As(ending.Usage, ui.Die("%v", err))
	case errors.Is(err, spec.ErrEngineDown), errors.Is(err, spec.ErrEngineNotOwned):
		return ending.As(ending.NotReady, ui.Die("%v: the Engine keeps the waits, and %s hands it the fleet", err, upWatchLine()))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	con.Info("%s", said)
	return 0
}
