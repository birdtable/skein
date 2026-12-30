package jobs

// hatch's hang guard counts a tier's wall time, and a tier queued for a
// slot is not hung. Under --cpu hatch names a control file in
// HATCH_BUDGET_CLOCK: a line "wait <who>" pauses its clock and "go"
// resumes it. skein job is the one place that knows when a
// slot's wait begins and ends, so it writes them.

import (
	"context"
	"path/filepath"
	"time"

	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

// budgetClock is the variable that names hatch's control file.
const budgetClock = "HATCH_BUDGET_CLOCK"

// AcquireClocked is Acquire once below says nothing (the disk floor,
// Floor), pausing the clock the file getenv's HATCH_BUDGET_CLOCK names while
// it waits: "wait <who>" when a wait begins, <who> the first holder or
// waiter ahead, or "disk", and "go" once it ends, with the slot or without
// it, so the clock is never left paused. A slot got while the disk fell
// below the floor is let go and waited for again; each wait on the disk is
// said on s.Waiting's side through tell. A wait on memory (room, a Room's
// Short, nil for none) goes the same way, the clock's word "memory". With the variable unset, or no
// wait, nothing is written to the clock. A line that can't be written is
// left: the clock is hatch's, and the job runs either way.
func AcquireClocked(ctx context.Context, s Spec, getenv func(string) string, below func() string, room func(mine *Holder) string, tell func(string)) (*Held, error) {
	path := getenv(budgetClock)
	paused := false
	pause := func(who string) {
		if path == "" {
			return
		}
		paused = true
		_ = clockLine(path, "wait "+who) //nolint:errcheck // fails open: hatch's clock, the job runs either way
	}
	defer func() {
		if paused {
			_ = clockLine(path, "go") //nolint:errcheck // fails open: hatch's clock, the job runs either way
		}
	}()
	told := s.Waiting
	s.Waiting = func(held, ahead []Holder) {
		if told != nil {
			told(held, ahead)
		}
		who := filepath.Base(s.Dir)
		switch {
		case len(held) > 0:
			who = held[0].Who()
		case len(ahead) > 0:
			who = ahead[0].Who()
		}
		pause(who)
	}
	for {
		if err := awaitRoom(ctx, s, below, room, func(what, why string) {
			tell(why)
			pause(what)
		}); err != nil {
			return nil, err
		}
		kspec.Mark("disk + NEW memory wait")
		h, err := Acquire(ctx, s)
		if err != nil || (below() == "" && (room == nil || room(&h.holder) == "")) {
			return h, err
		}
		if err := h.Release(); err != nil {
			return nil, err
		}
	}
}

// clockLine adds line to hatch's clock at path, through the machine the build
// wired.
func clockLine(path, line string) error {
	m, err := kspec.WiredJobMachine()
	if err != nil {
		return err
	}
	return m.AppendLine(path, line)
}

// DiskQueue is the queue a run holds a place in while it waits on the disk
// floor, so the watch can tell its agent's lead. DiskPlaces is how
// many it holds.
const (
	DiskQueue  = "disk-wait"
	DiskPlaces = 64
)

// onDisk is s's holder's place in DiskQueue, beside s's own queue; nil where
// it can't be had, and the run waits all the same (R9).
func onDisk(ctx context.Context, s Spec) *Held {
	s.Dir, s.Slots, s.Waiting = filepath.Join(filepath.Dir(s.Dir), DiskQueue), DiskPlaces, nil
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	h, err := Acquire(ctx, s)
	if err != nil {
		return nil
	}
	return h
}

// awaitRoom waits for the disk and then for memory, before s asks for its
// slot, calling wait with what it waits on ("disk", "memory") and why.
func awaitRoom(ctx context.Context, s Spec, below func() string, room func(*Holder) string, wait func(what, why string)) error {
	var mark *Held
	err := awaitDisk(ctx, below, func(why string) {
		wait("disk", why)
		mark = onDisk(ctx, s)
	})
	_ = mark.Release() //nolint:errcheck // fails open: the lock goes with the process
	if err != nil || room == nil {
		return err
	}
	return awaitMemory(ctx, s, room, func(why string) { wait("memory", why) })
}
