package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/jobs"
)

// pruneRound is the Engine's prune at a round's end (#4697, prune.Scheduled):
// due [disk] prune_every since the last, prune_floor_every while the disk
// is below its floor, or at once where a start (started, when the latest of
// the round's began to wait there) or a job began to wait on the floor since
// the last, it deletes what skein prune --apply would in every project's
// agents' folders, and says each deletion and what it could not do. The
// start is planned again next round, and the job reads the disk again, so
// each goes once the prune leaves the disk above its floor.
func pruneRound(ctx context.Context, fl *crew, started time.Time) {
	every, onFloor := fl.Tree.Machine.PruneTimes()
	below, _ := jobs.BelowFloor(fl.Dirs)    //nolint:errcheck // an unread disk is not below: the daily prune still runs
	asked, _ := jobs.DiskWaitBegan(fl.Dirs) //nolint:errcheck // an unread queue asks for nothing: the floor's own schedule still runs
	if started.After(asked) {
		asked = started
	}
	gone, failed := prune.Scheduled{Dirs: fl.Dirs, Roster: fl.Roster.Path(), Registry: doctor.Registry{}, Every: every, OnFloor: onFloor,
		Below: below != "", Asked: asked, Now: fl.Now(), Plan: rosterPrune(fl)}.Run(ctx)
	planPrune(gone)
	for _, f := range failed {
		con.Info("%s", con.Attn(f))
	}
}

// rosterPrune is skein prune's plan over a roster's agents' folders, with
// that roster's own config, for the Engine's prune.
func rosterPrune(fl *crew) func(context.Context, string) ([]prune.Item, error) {
	return func(ctx context.Context, roster string) ([]prune.Item, error) {
		t, code := loadTree(fl.Dirs, roster)
		if t == nil {
			return nil, fmt.Errorf("its config did not load (exit %d)", code)
		}
		f := t.Formation
		return prune.ForRoster(ctx, pruneDeps(fl.Dirs, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path()}, t.Machine.ScratchAfter(), statusRead{dirs: fl.Dirs}.sessionAlive(f), declaredIn(t)))
	}
}
