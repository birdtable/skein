package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

// shareLived has a Command the Engine's worker applies take the readings of
// the down agents' folders its fleet's rounds keep, and add to them. A
// command in a process of its own has none to take.
func (fl *crew) shareLived(ctx context.Context) {
	if fl.Lived == nil && takesTurns(ctx) {
		fl.Lived = loop.LiveOf(fl.Dirs.State, fl.Roster.Project)
	}
}

func (standing) Stamp(dir string) fingerprint.Print { return gitread.StampOf(dir) }
