package cmd

// What doctor says of the notices to the operator not delivered, as
// status says them (statusread.Notices): a warning, so doctor exits as it did.

import (
	"context"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/watch"
)

// readNotices is readHost, then the notices' warning of the roster at file.
func readNotices(ctx context.Context, d paths.Dirs, file string, r *DoctorReport) {
	readHost(ctx, d, file, r)
	if t := loadedRoster(d, file); t != nil {
		r.Warnings = append(r.Warnings, append(statusread.Notices{State: d.State, Reads: EngineReads}.Warnings(ctx, Engine.List, t.Formation.Project), watch.ProbeUnreadWarnings(ctx, t.Formation.Project, engineKept(d.State))...)...)
	}
}
