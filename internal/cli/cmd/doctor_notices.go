package cmd

// What doctor says of the notices to the operator not delivered, as
// status says them (statusread.Notices): a warning, so doctor exits as it did.

import (
	"context"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// readNotices is readHost, then the notices' warning of the roster at file, and
// that it names no tiers.
func readNotices(ctx context.Context, d paths.Dirs, file string, r *DoctorReport) {
	readHost(ctx, d, file, r)
	if t := loadedRoster(d, file); t != nil {
		r.Warnings = append(r.Warnings, statusread.Notices{State: d.State, Reads: EngineReads}.Warnings(ctx, Engine.List, t.Formation.Project)...)
		if said := t.Formation.NoTiers(); said != "" {
			r.Warnings = append(r.Warnings, said)
		}
	}
}
