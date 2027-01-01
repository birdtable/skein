package cmd

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// EngineStream is the client of skein-engine's stream of commits in a state
// folder, set by the binary; nil follows none, as in a test that sets none.
var EngineStream func(state string) spec.EngineStream //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// streamRetry is how long the watch waits to follow the Engine's stream
// again after it could not, or it ended.
const streamRetry = 10 * time.Second

// ledgerTrigger is the watch's trigger on what the fleet's commands and
// hooks wrote: the Engine's stream where one is wired and the state folder
// is a full path (plan.Pushed), else the poll of the ledger book reads.
// waiting is whether the last round queued a start on the machine's room,
// which another fleet's end then wakes; heard is told each of the fleet's
// agents' events on the stream.
func ledgerTrigger(ctx context.Context, fl *crew, book plan.Ledger, waiting func() bool, heard func(spec.Moved)) plan.Trigger {
	if EngineStream == nil || !filepath.IsAbs(fl.Dirs.State) {
		return plan.RunsChanged(watchPoll(), book)
	}
	return plan.Pushed(ctx, EngineStream(fl.Dirs.State).Follow, fl.Roster.Project, streamRetry, waiting, heard)
}

// FileMoves is the system's notice that one of a loop's files moved, until
// ctx ends, set by skein-engine; nil gives none, as in a run that hosts no
// loop.
var FileMoves func(ctx context.Context) func(paths []string) <-chan struct{} //nolint:gochecknoglobals // the binary's wiring, as EngineStream

// treeTold is the watch's notice of the roster's files, nil where there is
// none: the watch then looks each poll.
func treeTold(ctx context.Context) plan.Told {
	if FileMoves == nil {
		return nil
	}
	return FileMoves(ctx)
}
