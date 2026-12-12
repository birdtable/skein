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
		r.Warnings = append(r.Warnings, statusread.Notices{State: d.State, Reads: EngineReads}.Warnings(ctx, Engine.List, t.Formation.Project)...)
		r.Warnings = append(r.Warnings, probeUnreadWarnings(ctx, d.State, t.Formation.Project)...)
	}
}

// probeUnreadWarnings are the probes whose last runs in a row read nothing:
// a check that never reads is a check nobody is told by. A record that does
// not answer says nothing here, as the notices' warnings do (doctor reads
// the Engine's host elsewhere).
func probeUnreadWarnings(ctx context.Context, state, project string) []string {
	rows, err := engineKept(state).Probes(ctx, project)
	if err != nil {
		return nil
	}
	var out []string
	for _, w := range watch.ProbesUnread(rows) {
		out = append(out, "probe "+w+": see the probe.unread lines in the ledger")
	}
	return out
}
