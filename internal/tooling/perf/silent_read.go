package perf

// The silent budget's sampler: one read of a process, through go-proc, and
// the figures of a window between two reads. The read is a seam (ReadPid),
// so a control can plant what it reads.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// noSwitches is why a process's context switches are unread: go-proc reads
// none on any system yet, and skein adds no system's code of its own
// (arch.ports.24): the platform lane is asked for them.
const noSwitches = "go-proc gives no context switches"

// A PidRead is one read of a process: when it started, so two reads are
// known for one process; its CPU time, user and system; its context
// switches; and its memory, by the figure Footprint gives on this system.
// A figure the system did not give has its Read false and says why in its
// Unread, never 0 (R5).
type PidRead struct {
	Born time.Time

	CPU            time.Duration
	CPURead        bool
	CPUUnread      string
	Switches       int64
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
// reads for its start and CPU time, and go-proc's Footprint for its memory.
func ReadProcess(pid int) (PidRead, error) {
	table, err := proc.Table()
	if err != nil {
		return PidRead{}, fmt.Errorf("perf: the process table: %w", err)
	}
	p, ok := table[pid]
	if !ok {
		return PidRead{}, fmt.Errorf("perf: process %d: %w", pid, proc.ErrNoProcess)
	}
	r := PidRead{Born: p.Born.Time(), CPU: p.CPU, CPURead: p.CPURead, SwitchesUnread: noSwitches}
	if !p.CPURead {
		r.CPUUnread = "the system gave no CPU time for it"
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
// names it: "engine" or "worker".
type Watched struct {
	Of  string
	PID int
}

// SampleQuiet reads each process at the window's start and again once the
// window has passed, and is the figures of each, in watched's order: its
// CPU over the window and its wake-ups a second (Rates). A process the
// first read cannot find is an error; one gone by the second read, or
// started again under its pid, has its figures unread.
func SampleQuiet(ctx context.Context, watched []Watched, window time.Duration, read ReadPid) ([]Figure, error) {
	before := make([]PidRead, len(watched))
	for i, w := range watched {
		r, err := read(w.PID)
		if err != nil {
			return nil, fmt.Errorf("perf: the %s's first read: %w", w.Of, err)
		}
		before[i] = r
	}
	began := time.Now()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(window):
	}
	took := time.Since(began)
	var out []Figure
	for i, w := range watched {
		after, err := read(w.PID)
		if err != nil {
			out = append(out, unreadFigures(w.Of, fmt.Sprintf("it ended within the window: %v", err))...)
			continue
		}
		out = append(out, Rates(w.Of, before[i], after, took)...)
	}
	return out, nil
}

// Rates is of's figures from two reads of it, took apart: CPU as a percent
// of one core, and context switches a second. Reads of two processes, by
// their start, have every figure unread; so does a figure either read did
// not give.
func Rates(of string, before, after PidRead, took time.Duration) []Figure {
	if !before.Born.Equal(after.Born) {
		return unreadFigures(of, "its pid names another process by the window's end")
	}
	if took <= 0 {
		return unreadFigures(of, "the window took no time")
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
	wake := Figure{Name: SilentWakeups, Of: of}
	switch {
	case !before.SwitchesRead || !after.SwitchesRead:
		wake.Unread = first(before.SwitchesUnread, after.SwitchesUnread)
	case after.Switches < before.Switches:
		wake.Unread = "its context switches went back"
	default:
		wake.Value, wake.Read = float64(after.Switches-before.Switches)/took.Seconds(), true
	}
	return []Figure{cpu, wake}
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
