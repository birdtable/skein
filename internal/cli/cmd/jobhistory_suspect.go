package cmd

// the job runs that are told to their lead: a slot held too long, and a run
// the history kept as load-suspect.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// jobRunFindings are the findings of the slots stalled and the runs the history
// marked load-suspect, told to their agent and its lead.
func jobRunFindings(ctx context.Context, d paths.Dirs, f *formation.Formation, c map[string]roster.Job, from, now time.Time) []watch.Finding {
	return append(watch.SlotStallFindings(jobs.StalledRuns(d, f.Project, c, now), f.Agent), loadSuspectRuns(ctx, d, f, from, now)...)
}

// loadSuspectRuns are the findings for the runs the job history kept as
// load-suspect lately and not before from, told to their agent and its lead. A history that
// cannot be read tells none (R9: it fails open).
func loadSuspectRuns(ctx context.Context, d paths.Dirs, f *formation.Formation, from, now time.Time) []watch.Finding {
	if EngineJobHistory == nil {
		return nil
	}
	runs, err := EngineJobHistory(d.State).JobRuns(ctx, spec.JobRunsAsk{Machine: agentrows.Machine(), Since: now.Add(-watch.LoadSuspectWindow)})
	if err != nil {
		return nil
	}
	return watch.LoadSuspectFindings(runs, f.Agent, from, now)
}
