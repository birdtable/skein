//go:build cgo

package perf

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobRunWriters is how many runs are handed to the store's writer at once,
// which commits the ones waiting together.
const jobRunWriters = 256

// AppendJobRuns writes s.JobRuns ended runs of skein job on machine to the
// machine's database in d, spread over the week before now, as a busy
// fleet's jobs leave them: six jobs, a command of about 400 characters, a
// peak of memory and a tree each. No Engine may hold the database.
func AppendJobRuns(ctx context.Context, d paths.Dirs, s FleetDB, machine string, now time.Time) error {
	if s.JobRuns < 1 {
		return nil
	}
	w, err := store.OpenMachineWriter(ctx, d)
	if err != nil {
		return fmt.Errorf("perf: the machine's database: %w", err)
	}
	const week = 7*24*time.Hour - time.Hour // inside the week a start reads, however long the run takes
	from, step := now.Add(-week), week/time.Duration(s.JobRuns)
	errs := make([]error, jobRunWriters)
	var wg sync.WaitGroup
	for k := range jobRunWriters {
		wg.Go(func() {
			for i := k; i < s.JobRuns && errs[k] == nil; i += jobRunWriters {
				errs[k] = w.KeepJobRun(ctx, madeJobRun(machine, i, from.Add(time.Duration(i)*step)), time.Time{})
			}
		})
	}
	wg.Wait()
	if err := errors.Join(append(errs, w.Close())...); err != nil {
		return fmt.Errorf("perf: the machine's job runs: %w", err)
	}
	return nil
}

// madeJobRun is the i-th made-up run, started at.
func madeJobRun(machine string, i int, at time.Time) spec.JobRun {
	at = at.UTC().Truncate(time.Microsecond)
	end, exit := at.Add(time.Minute), 0
	return spec.JobRun{Machine: machine, Job: []string{"check", "tests", "lint", "build", "heavy-test", "push"}[i%6], Slot: i % 2,
		QueuedAt: at.Add(-time.Second), StartedAt: at, EndedAt: &end, Exit: &exit, Project: Project, Agent: agentName(i % 40), Kind: "builder",
		Priority: 1, Command: fmt.Sprintf("go test -count=1 -run '%sTestCase%05d' ./internal/app/observe ./internal/facts/ledger ./internal/database/store", strings.Repeat("TestACaseOfThisPart|", 14), i),
		LoadStart: new(4.5), LoadEnd: new(6.25), PressureStart: "normal", PressureEnd: "normal", CPUS: new(float64(i % 300)),
		RSSPeak: new(int64(200+i%800) << 20), LoadMax: new(9.5), LoadMean: new(5.5), Tree: fmt.Sprintf("%040x", i), Proves: "full"}
}
