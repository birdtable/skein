//go:build cgo

package perf

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobsPast is how far back a made-up job history goes: inside the seven days
// a job's start reads.
const jobsPast = 156 * time.Hour

// FillJobs gives the machine's database in d, which no program holds open, a
// history of n job runs on machine, as a fleet machine keeps it: four in
// five of the tests job, and a command of about 400 characters each.
func FillJobs(ctx context.Context, d paths.Dirs, machine string, n int) error {
	w, err := store.OpenMachineWriter(ctx, d)
	if err != nil {
		return err
	}
	now := time.Now()
	g, held := errgroup.WithContext(ctx)
	g.SetLimit(256)                     // the writer commits what waits at once in one transaction
	r := rand.New(rand.NewPCG(1, 5273)) //nolint:gosec // a made-up history: one seed, the same runs
	for i := range n {
		run := jobRun(r, machine, i, now.Add(-jobsPast+jobsPast*time.Duration(i)/time.Duration(n)))
		g.Go(func() error {
			if err := w.KeepJobRun(held, run, time.Time{}); err != nil {
				return fmt.Errorf("perf: job run %d: %w", i, err)
			}
			return nil
		})
	}
	return errors.Join(g.Wait(), w.Close())
}

// jobRun is the i-th run of a made-up history, begun at.
func jobRun(r *rand.Rand, machine string, i int, at time.Time) spec.JobRun {
	job := "tests"
	if i%5 == 4 {
		job = []string{"check", "lint", "build"}[i/5%3]
	}
	ended, exit := at.Add(time.Duration(5+r.IntN(90))*time.Second), 0
	cpu, rss, load := float64(r.IntN(200)), int64(200+r.IntN(900))<<20, float64(r.IntN(30))
	return spec.JobRun{
		Machine: machine, Job: job, Slot: i % 4, StartedAt: at, QueuedAt: at.Add(-time.Second), EndedAt: &ended, Exit: &exit,
		Project: "tidy", Agent: fmt.Sprintf("builder-%d", i%40+1), Kind: "builder", Priority: 50,
		Command:   fmt.Sprintf("go test ./internal/part%d -run '%s' -count=1", i%97, strings.Repeat("TestACaseOfThisPart|", 16+r.IntN(5))),
		LoadStart: &load, LoadEnd: &load, CPUS: &cpu, RSSPeak: &rss, LoadMax: &load, LoadMean: &load, Tree: fmt.Sprintf("%040x", i),
	}
}
