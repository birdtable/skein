// Package jobtake writes the fact of a job slot take (G-537): one line in
// the ledger for each hold, written once the slot is free, and the run's row
// in the Engine's job history, written at the take and again at the release.
package jobtake

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/jobspool"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// writeWait bounds each write to the job history: a run waits on nothing
// the Engine does (R9).
const writeWait = 2 * time.Second

// A History is where a take's run is kept beside the ledger's line: the
// Engine's job history of Machine, which keeps it as long as the machine
// says. Runs nil or Machine "" keeps none. Pulse reads the machine's load
// and memory pressure at the take and the release.
type History struct {
	Runs     spec.JobHistory
	Machine  string
	Kind     string
	Priority int
	Pulse    func() (*float64, string)
	// Measure starts reading what the run uses and the load it runs under,
	// and its stop returns what it read; nil measures nothing.
	Measure func() (stop func() Measured)
	// Tree reads the tree of the clean worktree at dir, for a run that
	// proves a tier (Proven); nil is CleanTree.
	Tree TreeAt
}

// Measured is what a run used and the load it ran under, each nil where it
// was not read (R5). Cores is the machine's, 0 unread.
type Measured struct {
	CPUS              *float64
	RSSPeak           *int64
	LoadMax, LoadMean *float64
	Cores             int
}

// A Timer times one take, from the ask to the release.
type Timer struct {
	asked, taken                 time.Time
	d                            paths.Dirs
	project, agent, job, command string
	h                            History
	run                          spec.JobRun
	told                         bool
	unconfined                   string
	stopMeasure                  func() Measured
	// tier and tree are what the run proves of the tree it runs on (Proving),
	// and treeNow reads the tree again at the release.
	tier, tree string
	treeNow    func() string
}

// Ask starts the wait for a slot of job. command comes masked.
func Ask(d paths.Dirs, project, agent, job, command string) *Timer {
	return &Timer{asked: time.Now(), d: d, project: project, agent: agent, job: job, command: command}
}

// Keeping has t keep its run in h too.
func (t *Timer) Keeping(h History) *Timer {
	t.h = h
	return t
}

// Taken marks slot as held, keeps the run so far in the job history, and
// says how long the wait was when it was more than a second.
func (t *Timer) Taken(ctx context.Context, slot int, tell func(string, ...any)) time.Duration {
	t.taken = time.Now()
	t.run = spec.JobRun{Machine: t.h.Machine, Job: t.job, Slot: slot, QueuedAt: instant(t.asked), StartedAt: instant(t.taken),
		Project: t.project, Agent: t.agent, Kind: t.h.Kind, Priority: t.h.Priority, Command: t.command, Proves: t.tier, Tree: t.tree}
	if t.h.Pulse != nil {
		t.run.LoadStart, t.run.PressureStart = t.h.Pulse()
	}
	if t.h.Measure != nil {
		t.stopMeasure = t.h.Measure()
	}
	t.keep(ctx, tell)
	waited := t.taken.Sub(t.asked)
	if waited > time.Second {
		tell("skein: %s slot %d, after %s\n", t.job, slot, waited.Round(time.Second))
	}
	return waited
}

// Unconfined has the take say why its command could signal any process of
// the user's, "" where it could not.
func (t *Timer) Unconfined(why string) { t.unconfined = why }

// Release frees the slot, then writes the take and the run's end with the
// command's exit: neither write is under the slot, and one that fails is
// said and changes nothing else (R9).
func (t *Timer) Release(ctx context.Context, free func() error, exit int, tell func(string, ...any)) {
	var used Measured
	if t.stopMeasure != nil {
		used = t.stopMeasure()
	}
	_ = free() //nolint:errcheck // a slot is also freed when its holder exits
	end := time.Now()
	take := ledger.Take{Job: t.job, Command: t.command, Start: t.taken, End: end, WaitedS: int64(t.taken.Sub(t.asked) / time.Second), Unconfined: t.unconfined}
	if err := ledger.Append(t.d, ledger.TakeLine(t.project, t.agent, take)); err != nil {
		tell("skein: this %s slot take was not recorded: %v\n", t.job, err)
	}
	ended := instant(end)
	t.run.EndedAt, t.run.Exit = &ended, &exit
	if t.run.Tree != "" && (t.treeNow == nil || t.treeNow() != t.run.Tree) {
		t.run.Tree = ""
	}
	if t.h.Pulse != nil {
		t.run.LoadEnd, t.run.PressureEnd = t.h.Pulse()
	}
	t.run.CPUS, t.run.RSSPeak, t.run.LoadMax, t.run.LoadMean = used.CPUS, used.RSSPeak, used.LoadMax, used.LoadMean
	t.run.LoadSuspect = spec.Suspect(exit, used.LoadMean, used.Cores)
	if t.run.LoadSuspect {
		tell("skein: %s\n", SuspectLine(t.job, exit, used))
	}
	t.keep(ctx, tell)
}

// SuspectLine says a red run ran under a load above the machine's cores, so
// the agent and its lead rerun it alone before they diagnose.
func SuspectLine(job string, exit int, u Measured) string {
	return fmt.Sprintf("%s exit %d at load %.0f on %d cores: rerun alone before you diagnose", job, exit, *u.LoadMean, u.Cores)
}

// keep writes the run as it is now, saying once in a run that one was not
// kept: the release writes it whole, so a take the Engine missed is kept
// then.
func (t *Timer) keep(ctx context.Context, tell func(string, ...any)) {
	if t.h.Runs == nil || t.h.Machine == "" {
		return
	}
	err := t.keepOne(ctx, t.run)
	if err != nil {
		jobspool.Put(t.d, t.run)
		if !t.told {
			t.told = true
			tell("skein: this %s run was not kept in the job history now, and is sent again at the next: %v\n", t.job, err)
		}
		return
	}
	jobspool.Drop(t.d, t.run)
	t.resend(ctx)
}

// keepOne writes r to the history, within writeWait.
func (t *Timer) keepOne(ctx context.Context, r spec.JobRun) error {
	ctx, cancel := context.WithTimeout(ctx, writeWait)
	defer cancel()
	return t.h.Runs.KeepJobRun(ctx, r, time.Time{})
}

// instant is t as the job history keeps it: UTC, to the microsecond, so the
// take's key and the release's are the same.
func instant(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
