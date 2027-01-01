package cmd

// job history's pieces below the command: a run's line in words, the
// narrowing in words, and where skein job keeps its runs.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/jobtake"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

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
	if o.Since != "" {
		w += " since " + o.Since
	}
	return w
}

// jobHistoryOf is where skein job keeps a run of kind's at priority: this
// machine's job history on the Engine, none without a client, with the
// load and memory pressure MachineInfo reads.
func jobHistoryOf(d paths.Dirs, kind string, priority int) jobtake.History {
	h := jobtake.History{Machine: agentrows.Machine(), Kind: kind, Priority: priority, Pulse: func() (*float64, string) {
		i := MachineInfo(d.State)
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

// memoryWithin bounds the read of what the last runs used, and memoryPast is
// how far back it looks.
const (
	memoryWithin = 2 * time.Second
	memoryPast   = 7 * 24 * time.Hour
)

// memoryNeeds is what a run of each job of all needs free
// (jobs.MemoryNeeds). A history that can't be read leaves machine.toml's
// sizes alone, said once with tell (R9).
func memoryNeeds(ctx context.Context, d paths.Dirs, all map[string]roster.Job, tell func(string, ...any)) map[string]int64 {
	if EngineJobHistory == nil {
		return jobs.MemoryNeeds(all, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, memoryWithin)
	defer cancel()
	peaks, err := EngineJobHistory(d.State).JobPeaks(ctx, spec.JobPeaksAsk{Machine: agentrows.Machine(), Since: time.Now().Add(-memoryPast), Runs: jobs.MemoryRuns})
	if err != nil {
		tell("skein: what the last runs used was not read, so this run waits for memory only by machine.toml's sizes: %v\n", err)
	}
	return jobs.MemoryNeeds(all, peaks)
}
