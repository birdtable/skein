package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/jobs"
)

// pruneRound is the Engine's prune at a round's end (prune.Scheduled): due [disk] prune_every
// since the last, prune_floor_every on the floor, or at once for a start the round queued there (onDisk)
// or a job that began to wait there since, it says why it runs, deletes what skein prune --apply would
// in every project's agents' folders, walking only a folder that changed since the last prune
// (prune.Weights), and says each deletion, what it could not do, and what it walked and in how long.
// A round with nothing due weighs nothing.
func pruneRound(ctx context.Context, fl *crew, onDisk []string) {
	every, onFloor := machineOf(fl.Tree.Machine).PruneTimes()
	below, _ := jobs.BelowFloor(fl.Dirs) //nolint:errcheck // an unread disk is not below: the daily prune still runs
	w, began := &prune.Weights{}, time.Time{}
	said := func(why string) {
		began = fl.Now()
		con.Info("the Engine's prune runs: %s", why)
	}
	gone, failed := prune.Scheduled{Dirs: fl.Dirs, Roster: fl.Roster.Path(), Registry: doctor.Registry{}, Every: every, OnFloor: onFloor,
		Below: below != "", Now: fl.Now(), Queued: onDisk, Waits: &fl.DiskWaits, JobWait: jobs.DiskWaitBegan,
		Plan: rosterPrune(fl, w.Weigh), Weights: w, Said: said}.Run(ctx)
	if began.IsZero() {
		return
	}
	planPrune(gone)
	for _, f := range failed {
		con.Info("%s", con.Attn(f))
	}
	con.Info("the Engine's prune walked %d folders and took %d from the last prune's weights, in %s",
		w.Walked, w.Reused, fl.Now().Sub(began).Round(time.Second))
}

// rosterPrune is skein prune's plan over a roster's agents' folders, with
// that roster's own config, for the Engine's prune, each folder weighed
// through weigh.
func rosterPrune(fl *crew, weigh prune.Weigher) func(context.Context, string) ([]prune.Item, error) {
	return func(ctx context.Context, roster string) ([]prune.Item, error) {
		t, code := loadTree(fl.Dirs, roster) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if t == nil {
			return nil, fmt.Errorf("its config did not load (exit %d)", code)
		}
		f := t.Formation
		return prune.ForRoster(ctx, pruneDeps(fl.Dirs, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path(), Weigh: weigh}, machineOf(t.Machine).ScratchAfter(), statusRead{dirs: fl.Dirs}.sessionAlive(f), declaredIn(t)))
	}
}
