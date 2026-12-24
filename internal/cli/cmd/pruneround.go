package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// prunePiece is the Engine's prune's name among a worker's background work.
const prunePiece = "prune"

// pruneRound is the Engine's prune at a round's end (prune.Scheduled): due [disk] prune_every
// since the last, prune_floor_every on the floor, or at once for a start the round queued there (onDisk)
// or a job that began to wait there since. The round only looks: it reads the mark, takes the
// machine's one prune, says why it runs, and hands the walk to bg, beside the round, under
// engine.round_limit as its own bound, so a round never waits on it. The walk deletes what
// skein prune would in every project's agents' folders, each delete in the fleet's turn,
// walking only a folder that changed since the last prune (prune.Weights), and says each
// deletion, what it could not do, and what it walked and in how long. A round with nothing due
// weighs nothing, and one whose prune another process runs leaves it to that one.
// It returns when to look again: when the next is due, and prune_floor_every from now at the
// latest, since nothing says that the disk fell below its floor. A prune cut at its bound goes on
// some minutes later, and one the disk does not wait for holds back while the loop is new.
func pruneRound(ctx context.Context, fl *crew, onDisk []string, bg *beside.Runner) (again time.Time) {
	m := machineOf(fl.Tree.Machine)
	every, onFloor := m.PruneTimes()
	below, _ := jobs.BelowFloor(fl.Dirs) //nolint:errcheck // an unread disk is not below: the daily prune still runs
	// the walk runs beside later rounds, which read the fleet again: it
	// takes what it reads of this one now
	w, dirs, now, project, to := &prune.Weights{}, fl.Dirs, fl.Now, fl.Roster.Project, fl.out()
	s := prune.Scheduled{Dirs: fl.Dirs, Roster: fl.Roster.Path(), Registry: doctor.Registry{}, Every: every, OnFloor: onFloor,
		Below: below != "", Now: fl.Now(), Began: bg.Began(), Clock: now, Queued: onDisk, Waits: &fl.DiskWaits, JobWait: jobs.DiskWaitBegan,
		Plan: rosterPrune(dirs, w.Weigh), Weights: w,
		Turn: func(ctx context.Context) (func(), bool) { return loop.Turn(ctx, project) }}
	again = s.Now.Add(onFloor)
	why := s.Due()
	if why == "" {
		if next := s.Next(); next.After(s.Now) && next.Before(again) {
			again = next
		}
		return again
	}
	release, err := s.Hold(ctx)
	if err != nil {
		return again
	}
	began := s.Now
	if !bg.Start(ctx, prunePiece, m.Engine.Rounds(), func(ctx context.Context) (string, error) {
		defer release()
		gone, failed := s.Prune(ctx)
		planPrune(to, gone)
		for _, f := range failed {
			to.Info("%s", to.Attn(f))
		}
		return fmt.Sprintf("walked %d folders and took %d from the last prune's weights, in %s",
			w.Walked, w.Reused, now().Sub(began).Round(time.Second)), ctx.Err()
	}) {
		release()
		return again
	}
	to.Info("the Engine's prune runs beside the round: %s", why)
	return again
}

// rosterPrune is skein prune's plan over a roster's agents' folders, with
// that roster's own config, for the Engine's prune, each folder weighed
// through weigh.
func rosterPrune(dirs paths.Dirs, weigh prune.Weigher) func(context.Context, string) ([]prune.Item, error) {
	return func(ctx context.Context, roster string) ([]prune.Item, error) {
		t, _, err := treeOr(dirs, roster, rostertree.Load) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if err != nil {
			return nil, fmt.Errorf("its config did not load: %w", err)
		}
		f := t.Formation
		return prune.ForRoster(ctx, pruneDeps(dirs, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path(), Weigh: weigh}, machineOf(t.Machine).ScratchAfter(), statusRead{dirs: dirs}.sessionAlive(f), declaredIn(t)))
	}
}
