package cmd

// What doctor reads of the agents' repos and worktrees, handed down to the
// application: what each job's rules catch among the repos' scripts on their
// default branch, as check says it, the commands no job's own names, and each worktree's links
// and copies of a protected folder (11.5).

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/doctor/location"
	"github.com/birdtable/skein/internal/app/doctor/worktrees"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Disk reads the worktrees doctor walks: cmd/skein's disk adapter, wired as
// GitRead is. nil walks nothing.
var Disk doctorDisk //nolint:gochecknoglobals // wired once by main, as GitRead is

// doctorDisk is what doctor reads of a folder: its entries and links for the
// walk, and whether others can write it.
type doctorDisk interface {
	location.Disk
	doctor.Modes
}

// readWorktrees is readWorkspaces, then the jobs' catches and the walk of
// each agent's worktree, for the roster at file; nothing more without one.
func readWorktrees(ctx context.Context, d paths.Dirs, file string, r *DoctorReport) {
	readNotices(ctx, d, file, r)
	r.Jobs = []string{}
	t := loadedRoster(d, file)
	if t == nil {
		return
	}
	js := machineOf(t.Machine).Jobs
	lines, warn := jobs.Catching(js)
	r.Jobs, r.Warnings = slices.Concat(r.Jobs, lines, jobs.ShellJobs(js), jobs.OutsideJobs(js)), slices.Concat(r.Warnings, warn, jobs.IgnoredEnv(js), jobs.OwnMissing(d, js, time.Now()))
	if w := jobs.BlockWarning(spec.Wired.SignalBlock()); w != "" && len(js) > 0 {
		r.Warnings = append(r.Warnings, w)
	}
	if Disk == nil {
		return
	}
	plugin, _ := pluginDir(d) //nolint:errcheck // with no data folder there is no plugin to protect
	found, unread := worktrees.Read(Disk, worktrees.Agents(t.Formation, d), worktrees.Protected(d.Config, plugin))
	r.Warnings, r.Unread = append(r.Warnings, found...), append(r.Unread, unread...)
	shared, unread := doctor.SharedFolders(Disk, sharedFolders(d, t.Formation))
	r.Warnings, r.Unread = append(r.Warnings, shared...), append(r.Unread, unread...)
}

// sharedFolders are the folders of f no other account should write: each
// agent's worktree, each main clone and skein's own state folder.
func sharedFolders(d paths.Dirs, f *roster.Formation) []doctor.Named {
	var out []doctor.Named
	for _, a := range worktrees.Agents(f, d) {
		out = append(out, doctor.Named{Name: a.Name + "'s worktree", Path: a.Worktree})
	}
	for _, dir := range cloneDirs(d, f) {
		out = append(out, doctor.Named{Name: "a main clone", Path: dir})
	}
	return append(out, doctor.Named{Name: "skein's state folder", Path: d.State})
}
