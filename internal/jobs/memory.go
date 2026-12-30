package jobs

// skein job's wait on memory: a run whose job's need is known
// starts only while that much is free, as a start does, or while no other run
// holds a slot. One run always goes, so none waits for ever.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// memoryEvery is how often a wait on memory reads it again.
	memoryEvery = 5 * time.Second
	// memoryClaim is how long a run that took its slot is counted at its
	// whole need: a test run takes its memory over its first minutes, and
	// until then the machine reads as free. A start's claim is as long.
	memoryClaim = 2 * time.Minute
	// memoryRuns is how many of a job's last runs say what it needs.
	memoryRuns = 5
	// MemoryQueue is the queue of one place where the runs that wait on
	// memory wait, in turn: the one that holds it goes next, so small runs
	// never keep a big one waiting.
	MemoryQueue = "memory-wait"
)

// MemoryNeeds is what a run of each job of all needs free, in bytes: its
// memory in machine.toml, else the most its last runs in runs used. A job
// with neither is not in it.
func MemoryNeeds(all map[string]roster.Job, runs []kspec.JobRun) map[string]int64 {
	needs, seen := map[string]int64{}, map[string]int{}
	for _, r := range slices.Backward(runs) { // the history reads oldest first
		if r.RSSPeak == nil || seen[r.Job] == memoryRuns {
			continue
		}
		seen[r.Job]++
		needs[r.Job] = max(needs[r.Job], *r.RSSPeak)
	}
	for name, j := range all {
		if n, err := roster.ParseSize(j.Memory); j.Memory != "" && err == nil {
			needs[name] = n
		}
	}
	return needs
}

// A Room is what a run of the job Name asks of the machine's memory.
type Room struct {
	Dirs  paths.Dirs
	Jobs  map[string]roster.Job
	Name  string
	Needs map[string]int64 // MemoryNeeds
	// Mark is kspec.EnvJob's value: a run started inside another job's run
	// does not wait, since that one would wait for it.
	Mark string
	Out  io.Writer
}

// Short is why the run waits now, "" where it may go: mine is the slot it
// holds, nil before it has one. It is nil for a run that never waits on
// memory. What can't be read lets the run go, said once on Out (R9).
func (r Room) Short() func(mine *Holder) string {
	need := r.Needs[r.Name]
	if need <= 0 {
		return nil
	}
	if _, inside := around(r.Dirs, r.Jobs, r.Mark); inside {
		return nil
	}
	told := false
	return func(mine *Holder) string {
		why, err := r.short(need, mine, time.Now())
		if err != nil && !told {
			told = true
			_, _ = fmt.Fprintf(r.Out, "skein: the free memory was not checked: %v\n", err) //nolint:errcheck // a stderr that fails has no one to tell
		}
		return why
	}
}

func (r Room) short(need int64, mine *Holder, now time.Time) (string, error) {
	m, err := kspec.WiredJobMachine()
	if err != nil {
		return "", err
	}
	free := m.Memory().Free()
	if free == nil {
		return "", errors.New("the system did not say how much is free")
	}
	qs, err := Queues(r.Dirs, r.Jobs)
	if err != nil {
		return "", err
	}
	others, claimed := 0, int64(0)
	for _, q := range qs {
		for _, h := range q.Status.Holders {
			if !before(h, mine) {
				continue
			}
			others++
			if now.Sub(h.Since) < memoryClaim {
				claimed += r.Needs[h.Job]
			}
		}
	}
	left := max(*free-claimed, 0)
	if others == 0 || left >= need {
		return "", nil
	}
	why := fmt.Sprintf("waits for memory: %s GB free, needs %s", gigabytes(left), gigabytes(need))
	if claimed > 0 {
		why += fmt.Sprintf(" (%s more is kept for runs that just started)", gigabytes(min(claimed, *free)))
	}
	return why, nil
}

// before is whether the run holding h goes ahead of the one holding mine:
// every other does while mine holds no slot, and of two that hold one, the
// first to take it, so two that see each other never both let go.
func before(h Holder, mine *Holder) bool {
	switch {
	case mine == nil:
		return true
	case !h.Since.Equal(mine.Since):
		return h.Since.Before(mine.Since)
	}
	return h.PID < mine.PID
}

func gigabytes(n int64) string { return fmt.Sprintf("%.1f", float64(n)/(1<<30)) }

// awaitMemory returns once room says nothing and no run waits on memory
// ahead of s's, or when ctx ends, calling wait once with why it waits.
func awaitMemory(ctx context.Context, s Spec, room func(*Holder) string, wait func(string)) error {
	s.Dir, s.Slots, s.Waiting = filepath.Join(filepath.Dir(s.Dir), MemoryQueue), 1, nil
	why := room(nil)
	if why == "" {
		why = memoryAhead(s)
	}
	if why == "" {
		return nil
	}
	wait(why)
	turn, _ := Acquire(ctx, s) //nolint:errcheck // fails open: without its turn it waits all the same
	defer turn.Release()       //nolint:errcheck // fails open: the lock goes with the process
	for ctx.Err() == nil {
		now := room(nil)
		if now == "" {
			return nil
		}
		why = now
		select {
		case <-ctx.Done():
		case <-time.After(memoryEvery):
		}
	}
	return fmt.Errorf("%s: %w", why, context.Cause(ctx))
}

// memoryAhead is why s waits behind the run whose turn on memory it is, ""
// where none waits, where s's goes first, and where it can't be read (R9).
func memoryAhead(s Spec) string {
	st, err := Read(s.Dir, s.Slots)
	if err != nil {
		return ""
	}
	for _, h := range st.Holders {
		if h.Priority >= s.Holder.Priority {
			return "waits for memory: " + h.Who() + " waits for it ahead of this run"
		}
	}
	return ""
}
