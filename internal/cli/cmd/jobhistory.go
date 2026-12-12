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
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/jobtake"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// EngineJobHistory is the client of the job history on skein-engine's socket
// in a state folder: nil keeps none, as in a test that sets none.
var EngineJobHistory func(state string) spec.JobHistory //nolint:gochecknoglobals // the binary's wiring, as EngineRoom

// JobHistoryOptions are job history's arguments: the runs started within
// Since, 0 for every run kept, and Agent's alone where it is set.
type JobHistoryOptions struct {
	Since time.Duration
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
// first.
func JobHistory(ctx context.Context, d paths.Dirs, o JobHistoryOptions) int {
	if EngineJobHistory == nil {
		return ending.As(ending.NotReady, ui.Die("this skein keeps no job history"))
	}
	ask := spec.JobRunsAsk{Machine: agentrows.Machine(), Agent: o.Agent}
	if o.Since > 0 {
		ask.Since = time.Now().Add(-o.Since)
	}
	runs, err := EngineJobHistory(d.State).JobRuns(ctx, ask)
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return ending.As(ending.NotReady, ui.Die("the job history was not read: skein is not up (skein engine start --apply)"))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the job history was not read: %v", err))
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

// spent is r's wait, run time, exit and the load at each end, in words.
func spent(r spec.JobRun) string {
	parts := []string{"waited " + r.Waited().Round(time.Second).String()}
	if ran, ok := r.Ran(); ok {
		parts = append(parts, "ran "+ran.Round(time.Second).String(), "exit "+strconv.Itoa(*r.Exit))
	} else {
		parts = append(parts, "no end")
	}
	parts = append(parts, "load "+loadWord(r.LoadStart)+"→"+loadWord(r.LoadEnd))
	if r.CPUS != nil {
		parts = append(parts, fmt.Sprintf("cpu %.0fs", *r.CPUS))
	}
	if r.RSSPeak != nil {
		parts = append(parts, fmt.Sprintf("peak %d MB", *r.RSSPeak>>20))
	}
	if r.LoadMax != nil {
		parts = append(parts, "load max "+loadWord(r.LoadMax)+" mean "+loadWord(r.LoadMean))
	}
	if r.LoadSuspect {
		parts = append(parts, "load-suspect")
	}
	return strings.Join(parts, ", ")
}

// loadWord is a load as a line shows it, "?" unread.
func loadWord(l *float64) string {
	if l == nil {
		return "?"
	}
	return fmt.Sprintf("%.1f", *l)
}

// sinceWords is o's narrowing, in words.
func sinceWords(o JobHistoryOptions) string {
	var w string
	if o.Agent != "" {
		w += " of " + o.Agent
	}
	if o.Since > 0 {
		w += " in the last " + o.Since.String()
	}
	return w
}

// jobHistoryOf is where skein job keeps a run of kind's at priority: this
// machine's job history on the Engine, none without a client, with the
// load and memory pressure machineInfo reads.
func jobHistoryOf(d paths.Dirs, kind string, priority int) jobtake.History {
	h := jobtake.History{Machine: agentrows.Machine(), Kind: kind, Priority: priority, Pulse: func() (*float64, string) {
		i := machineInfo(d.State)
		return i.Load, i.Pressure
	}}
	h.Measure = func() func() jobtake.Measured {
		stop := jobs.Sample(jobs.MachineReads(), jobs.SampleEvery)
		return func() jobtake.Measured {
			u := stop()
			return jobtake.Measured{CPUS: u.CPUS, RSSPeak: u.RSSPeak, LoadMax: u.LoadMax, LoadMean: u.LoadMean, Cores: u.Cores}
		}
	}
	if EngineJobHistory != nil {
		h.Runs = EngineJobHistory(d.State)
	}
	return h
}

// loadSuspectRuns are the findings for the runs the job history kept as
// load-suspect lately, told to their agent and its lead. A history that
// cannot be read tells none (R9: it fails open).
func loadSuspectRuns(ctx context.Context, d paths.Dirs, f *formation.Formation, now time.Time) []watch.Finding {
	if EngineJobHistory == nil {
		return nil
	}
	runs, err := EngineJobHistory(d.State).JobRuns(ctx, spec.JobRunsAsk{Machine: agentrows.Machine(), Since: now.Add(-watch.LoadSuspectWindow)})
	if err != nil {
		return nil
	}
	return watch.LoadSuspectFindings(runs, f.Agent, now)
}
