package perf

// The silent budget's sampler: one read of a process, through go-proc, and
// the figures of a window between two reads. The read is a seam (ReadPid),
// so a control can plant what it reads.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// readEvery is the longest between two reads of a window, and readsLeast the
// fewest reads one is cut into. A window is read more than twice for the
// context switches alone: an ended thread takes its count with it
// (proc.Switches), which loses the interval it ended in and not the window.
const (
	readEvery  = 10 * time.Second
	readsLeast = 10
)

// A PidRead is one read of a process: when it was read; when the process
// started, so two reads are known for one process; its CPU time, user and
// system; its context switches, those it made by waiting where the system
// tells them apart; and its memory, by the figure Footprint gives on this
// system. A figure the system did not give has its Read false and says why
// in its Unread, never 0 (R5).
type PidRead struct {
	At   time.Time
	Born time.Time

	CPU            time.Duration
	CPURead        bool
	CPUUnread      string
	Switches       uint64
	SwitchesRead   bool
	SwitchesUnread string
	Memory         int64
	MemoryKind     string
	MemoryRead     bool
	MemoryUnread   string
}

// ReadPid reads process pid. An error is a process the read could not
// find, never a figure it was refused, which its PidRead says.
type ReadPid func(pid int) (PidRead, error)

// ReadProcess is the ReadPid of this machine: the process table go-proc
// reads for its start and CPU time, and go-proc's SwitchesOf and Footprint
// for its context switches and its memory.
func ReadProcess(pid int) (PidRead, error) {
	table, err := proc.Table()
	if err != nil {
		return PidRead{}, fmt.Errorf("perf: the process table: %w", err)
	}
	p, ok := table[pid]
	if !ok {
		return PidRead{}, fmt.Errorf("perf: process %d: %w", pid, proc.ErrNoProcess)
	}
	r := PidRead{At: time.Now(), Born: p.Born.Time(), CPU: p.CPU, CPURead: p.CPURead}
	if !p.CPURead {
		r.CPUUnread = "the system gave no CPU time for it"
	}
	s, err := proc.SwitchesOf(pid)
	switch {
	case errors.Is(err, proc.ErrNoProcess):
		return PidRead{}, fmt.Errorf("perf: process %d ended as it was read: %w", pid, err)
	case err != nil:
		r.SwitchesUnread = err.Error()
	case s.VoluntaryRead:
		r.Switches, r.SwitchesRead = s.Voluntary, true
	case s.TotalRead:
		r.Switches, r.SwitchesRead = s.Total, true
	default:
		r.SwitchesUnread = "the system gave no context switches for it"
	}
	n, kind, err := proc.Footprint(pid)
	switch {
	case err == nil:
		r.Memory, r.MemoryKind, r.MemoryRead = n, string(kind), true
	case errors.Is(err, proc.ErrNoProcess):
		return PidRead{}, fmt.Errorf("perf: process %d ended as it was read: %w", pid, err)
	default:
		r.MemoryUnread = err.Error()
	}
	return r, nil
}

// A Watched is a process the sampler reads, and whose it is, as a Figure
// names it: "engine", which runs its fleets' loops inside it, or "database",
// the skein-database it started.
type Watched struct {
	Of  string
	PID int
}

// SampleQuiet reads each process as the window starts and through it until
// it has passed, readEvery apart at most, and is the figures of each, in
// watched's order: its CPU over the window and its wake-ups a second
// (Rates). A process the first read cannot find is an error; one gone later,
// or started again under its pid, has its figures unread.
func SampleQuiet(ctx context.Context, watched []Watched, window time.Duration, read ReadPid) ([]Figure, error) {
	reads := make([][]PidRead, len(watched))
	for i, w := range watched {
		r, err := read(w.PID)
		if err != nil {
			return nil, fmt.Errorf("perf: the %s's first read: %w", w.Of, err)
		}
		reads[i] = []PidRead{r}
	}
	ended := make([]error, len(watched))
	tick := time.NewTicker(max(min(readEvery, window/readsLeast), 1))
	defer tick.Stop()
	for began := time.Now(); time.Since(began) < window; {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
		for i, w := range watched {
			if ended[i] != nil {
				continue
			}
			r, err := read(w.PID)
			if err != nil {
				ended[i] = err
				continue
			}
			reads[i] = append(reads[i], r)
		}
	}
	var out []Figure
	for i, w := range watched {
		if ended[i] != nil {
			out = append(out, unreadFigures(w.Of, fmt.Sprintf("it ended within the window: %v", ended[i]))...)
			continue
		}
		out = append(out, Rates(w.Of, reads[i])...)
	}
	return out, nil
}

// Rates is of's figures from its reads, in the order they were made: CPU as
// a percent of one core from the first to the last, and context switches a
// second (wakeups). Reads of two processes, by their start, have every
// figure unread; so does a figure a read it needs did not give.
func Rates(of string, reads []PidRead) []Figure {
	if len(reads) < 2 {
		return unreadFigures(of, noTime)
	}
	before, after := reads[0], reads[len(reads)-1]
	if slices.ContainsFunc(reads, func(r PidRead) bool { return !r.Born.Equal(before.Born) }) {
		return unreadFigures(of, "its pid names another process by the window's end")
	}
	took := after.At.Sub(before.At)
	if took <= 0 {
		return unreadFigures(of, noTime)
	}
	cpu := Figure{Name: SilentCPU, Of: of}
	switch {
	case !before.CPURead || !after.CPURead:
		cpu.Unread = first(before.CPUUnread, after.CPUUnread)
	case after.CPU < before.CPU:
		cpu.Unread = "its CPU time went back"
	default:
		cpu.Value, cpu.Read = 100*(after.CPU-before.CPU).Seconds()/took.Seconds(), true
	}
	return []Figure{cpu, wakeups(of, reads, took)}
}

// wakeups is of's context switches a second over the intervals between
// reads in which its count rose, since one it fell in lost an ended thread's.
// Under three quarters of took counted so is unread: too little of the
// window was seen.
func wakeups(of string, reads []PidRead, took time.Duration) Figure {
	wake := Figure{Name: SilentWakeups, Of: of}
	var gained uint64
	var counted time.Duration
	for i := 1; i < len(reads); i++ {
		from, to := reads[i-1], reads[i]
		if !from.SwitchesRead || !to.SwitchesRead {
			wake.Unread = first(from.SwitchesUnread, to.SwitchesUnread)
			return wake
		}
		if to.Switches >= from.Switches {
			gained += to.Switches - from.Switches
			counted += to.At.Sub(from.At)
		}
	}
	if counted <= 0 || counted < took/4*3 {
		wake.Unread = fmt.Sprintf("its context switches went back in all but %s of %s", counted.Round(time.Second), took.Round(time.Second))
		return wake
	}
	wake.Value, wake.Read = float64(gained)/counted.Seconds(), true
	return wake
}

// unreadFigures is of's figures, each unread for why.
func unreadFigures(of, why string) []Figure {
	return []Figure{{Name: SilentCPU, Of: of, Unread: why}, {Name: SilentWakeups, Of: of, Unread: why}}
}

// first is the first of whys that says something, or a reason of its own.
func first(whys ...string) string {
	for _, w := range whys {
		if w != "" {
			return w
		}
	}
	return "the read gave none"
}
