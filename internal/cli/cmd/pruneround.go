package cmd

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/jobs"
)

// pruneRound is the Engine's prune at a round's end (#4697, prune.Scheduled): due [disk] prune_every
// since the last, prune_floor_every on the floor, or at once for a start the round queued there (onDisk)
// or a job that began to wait there since, it deletes what skein prune --apply would in every project's
// agents' folders, and says each deletion and what it could not do.
func pruneRound(ctx context.Context, fl *crew, onDisk []string) {
	every, onFloor := machineOf(fl.Tree.Machine).PruneTimes()
	below, _ := jobs.BelowFloor(fl.Dirs) //nolint:errcheck // an unread disk is not below: the daily prune still runs
	gone, failed := prune.Scheduled{Dirs: fl.Dirs, Roster: fl.Roster.Path(), Registry: doctor.Registry{}, Every: every, OnFloor: onFloor,
		Below: below != "", Now: fl.Now(), Queued: onDisk, Waits: &fl.DiskWaits, JobWait: jobs.DiskWaitBegan, Plan: rosterPrune(fl)}.Run(ctx)
	planPrune(gone)
	for _, f := range failed {
		con.Info("%s", con.Attn(f))
	}
}

// rosterPrune is skein prune's plan over a roster's agents' folders, with
// that roster's own config, for the Engine's prune.
func rosterPrune(fl *crew) func(context.Context, string) ([]prune.Item, error) {
	return func(ctx context.Context, roster string) ([]prune.Item, error) {
		t, code := loadTree(fl.Dirs, roster) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if t == nil {
			return nil, fmt.Errorf("its config did not load (exit %d)", code)
		}
		f := t.Formation
		return prune.ForRoster(ctx, pruneDeps(fl.Dirs, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path()}, machineOf(t.Machine).ScratchAfter(), statusRead{dirs: fl.Dirs}.sessionAlive(f), declaredIn(t)))
	}
}
