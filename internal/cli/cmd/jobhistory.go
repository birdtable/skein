package cmd

// job history, skein job's runs as the Engine keeps them: when each was
// queued, took its slot and ended, its exit, and the machine's load and
// memory pressure at its start and end. skein job writes each run there at
// its take and again at its release; a run with no end died first, or still
// runs.

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineJobHistory is the client of the job history on skein-engine's socket
// in a state folder: nil keeps none, as in a test that sets none.
var EngineJobHistory func(state string) spec.JobHistory //nolint:gochecknoglobals // the binary's wiring, as EngineRoom

// JobHistoryOptions are job history's arguments: the runs started since
// Since, as ParseSince reads it, "" for every run kept, and Agent's alone where it is set.
type JobHistoryOptions struct {
	Since string
	Agent string
	JSON  bool
}

// jobRunJSON is one run as --json gives it: the row, and its wait and run
// time in seconds, ran_s absent while it has no end.
type jobRunJSON struct {
	spec.JobRun
	WaitedS int64  `json:"waited_s"`
	RanS    *int64 `json:"ran_s,omitempty"`
}

// JobHistory prints this machine's job runs the Engine keeps, the oldest
// first, the Engine started for a person where it is down (wakeForPast).
func JobHistory(ctx context.Context, d paths.Dirs, o JobHistoryOptions) int {
	if EngineJobHistory == nil {
		return ending.As(ending.NotReady, ui.Die("this skein keeps no job history"))
	}
	ask := spec.JobRunsAsk{Machine: agentrows.Machine(), Agent: o.Agent}
	if o.Since != "" {
		at, err := ParseSince(o.Since, time.Now())
		if err != nil {
			return ending.As(ending.Usage, ui.Die("%v", err))
		}
		ask.Since = at
	}
	if code := wakeForPast(ctx, d, "to read the history", o.JSON); code != 0 {
		return code
	}
	runs, err := EngineJobHistory(d.State).JobRuns(ctx, ask)
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return because(engineCause(err), ending.As(ending.NotReady, ui.Die("the job history was not read: skein is not up. %s", reasons.StartIt())))
	case err != nil:
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("the job history was not read: %v", err)))
	case o.JSON:
		out := make([]jobRunJSON, 0, len(runs))
		for _, r := range runs {
			j := jobRunJSON{JobRun: r, WaitedS: int64(r.Waited() / time.Second)}
			if ran, ok := r.Ran(); ok {
				s := int64(ran / time.Second)
				j.RanS = &s
			}
			out = append(out, j)
		}
		return printJSON(out)
	case len(runs) == 0:
		con.Log("%s", con.Note("no job run is kept for this machine"+sinceWords(o)))
		return 0
	}
	for _, r := range runs {
		con.Info("%s%s%s%s%s", con.Column(clock.Stamp(r.StartedAt), 22), con.Column(r.Job, 14),
			con.Column(cmp.Or(r.Agent, "a person"), 20), con.Column(spent(r), 34), con.Note(r.Command))
	}
	return 0
}
