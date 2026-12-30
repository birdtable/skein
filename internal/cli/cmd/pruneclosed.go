package cmd

import (
	"context"
	"strings"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// closedPiece is the name of clean stops' prunes among a worker's background
// work, as status says it.
const closedPiece = "a stop's prune"

// pruneClosed starts the prunes fl's clean stops handed over (pruneStopped)
// beside the round, one agent after another, under engine.round_limit as their
// bound. Where one such piece still runs it takes a later close too, and what
// it did not come to waits for the next round's end.
func pruneClosed(ctx context.Context, fl *crew, bg *beside.Runner) {
	project, dirs, to := fl.Roster.Project, fl.Dirs, fl.out()
	if loop.NextClosed(project) == nil {
		return
	}
	bg.Start(ctx, closedPiece, machineOf(fl.Tree.Machine).Engine.Rounds(), func(ctx context.Context) (string, error) {
		var said []string
		for h := loop.NextClosed(project); h != nil && ctx.Err() == nil; h = loop.NextClosed(project) {
			said = append(said, pruneHanded(ctx, to, dirs, project, h))
			h.Done()
		}
		return strings.Join(said, ", "), ctx.Err()
	})
}

// pruneHanded is the prune of one closed agent's old scratch, said on to, and
// what it came to. The agent may have started again since: in each turn of the
// fleet that something would go, the close must still stand, and what runs is
// read again. A session whose process the close did not read can't be told
// from the same conversation resumed, so then it counts as one that runs.
func pruneHanded(ctx context.Context, to *look.Session, dirs paths.Dirs, project string, h *loop.Handed) string {
	f, closed := h.Tree.Formation, closedSession{}
	if h.PID > 0 {
		closed = closedSession{ID: h.Session, PID: h.PID}
	}
	gone, failed, stays := prune.Closed{
		Plan: func(ctx context.Context) ([]prune.Item, error) {
			deps := stoppedDeps(dirs, h.Tree)
			deps.Weigh = prune.Walk // what its walk added up: a second walk for the disk it takes ends for no bound
			return prune.ForStopped(ctx, h.Name, deps)
		},
		Turn: func(ctx context.Context) (func(), bool) { return loop.Turn(ctx, project) },
		Stays: func(ctx context.Context) string {
			if !h.Stands() {
				return h.Name + " was started again"
			}
			runs, why := statusRead{dirs: dirs}.aliveBut(ctx, f, h.Name, h.Dir, closed)
			if runs {
				return h.Name + " runs again"
			}
			return why
		},
	}.Prune(ctx)
	planPrune(to, gone)
	for _, line := range failed {
		to.Info("%s", to.Attn(line))
	}
	if stays != "" {
		to.Info("%s", to.Attn(h.Name+"'s old scratch is left to the next prune: "+stays))
		return h.Name + " left to the next prune"
	}
	return h.Name + ": " + plural(len(gone), "item", "items") + " deleted"
}
