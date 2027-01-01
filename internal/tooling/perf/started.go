package perf

// What skein starts beside its two programs: each hook of a session is a
// process of its own, and so is the wait beside an agent at its prompt. A
// run that reads the Engine and skein-database alone calls work moved out of
// them into a hook a gain. So the started budget reads the hooks' CPU and
// the waits' memory too, each apart, and the sum of them all. Its limits
// are started.json's, for the busy window and for the rest after it.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// Whose a started figure is, beside the two programs': every hook process
// that ended, every wait beside an agent, each start of a job run, each
// status a person asked for, and all of them with the two programs.
const (
	StartedHooks    = "hooks"
	StartedWaits    = "waits"
	StartedJobs     = "jobs"
	StartedShows    = "shows"
	StartedTogether = "together"
)

// StartedLate is the figure of the calls a busy window began late. One that
// starts late costs less than it should, so the window's other figures say
// nothing where the runner did not keep up.
const StartedLate = "calls_late"

// lateAfter is how far behind its time a call may begin.
const lateAfter = time.Second

// LateFigure is how many calls began late, of how long after its time each
// one did; a run that timed none has it unread.
func LateFigure(behind []time.Duration) Figure {
	if len(behind) == 0 {
		return Figure{Name: StartedLate, Of: StartedHooks, Unread: "no call was timed"}
	}
	n := 0
	for _, d := range behind {
		if d > lateAfter {
			n++
		}
	}
	return Figure{Name: StartedLate, Of: StartedHooks, Value: float64(n), Read: true}
}

// The time that 95 and 99 in 100 of a busy window's hooks end within, each
// from its process's start to its end, in milliseconds: a session waits that
// long at a tool call. The first moves little from run to run, so it holds
// what most calls cost; the second finds the few that wait behind something.
const (
	StartedP95 = "p95_ms"
	StartedP99 = "p99_ms"
)

// TookFigures are the 95th and 99th percentile of took, what each hook took;
// a run in which none ended has them unread.
func TookFigures(took []time.Duration) []Figure {
	at := func(name string, q float64) Figure {
		if len(took) == 0 {
			return Figure{Name: name, Of: StartedHooks, Unread: "no hook ended"}
		}
		return Figure{Name: name, Of: StartedHooks, Value: float64(Percentile(took, q).Microseconds()) / 1000, Read: true}
	}
	return []Figure{at(StartedP95, 0.95), at(StartedP99, 0.99)}
}

// Percentile is the time the share q, 0 to 1, of took ended within; took is
// at least one.
func Percentile(took []time.Duration, q float64) time.Duration {
	sorted := slices.Sorted(slices.Values(took))
	return sorted[int(q*float64(len(sorted)-1))]
}

// A HookEntry is one process a session starts for an event, as hooks.json
// names it: the program, its arguments, and whether the session goes on
// without waiting for it (asyncRewake).
type HookEntry struct {
	Program string
	Args    []string
	Async   bool
}

// EntriesFor is each process hooksJSON starts on event for a call of tool,
// which is "" for an event of no tool and takes every group then. An entry
// that is no command, an HTTP hook, starts no process and is left out.
func EntriesFor(hooksJSON []byte, event, tool string) ([]HookEntry, error) {
	var f struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string   `json:"type"`
				Command string   `json:"command"`
				Args    []string `json:"args"`
				Async   bool     `json:"asyncRewake"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(hooksJSON, &f); err != nil {
		return nil, fmt.Errorf("perf: hooks.json: %w", err)
	}
	var out []HookEntry
	for _, g := range f.Hooks[event] {
		if tool != "" && g.Matcher != "" && g.Matcher != "*" {
			takes, err := MatcherTakes(g.Matcher, tool)
			if err != nil {
				return nil, err
			}
			if !takes {
				continue
			}
		}
		for _, h := range g.Hooks {
			if h.Type == "command" {
				out = append(out, HookEntry{Program: h.Command, Args: h.Args, Async: h.Async})
			}
		}
	}
	return out, nil
}

// CPUFigure is of's CPU where its processes took cpu in all over window, as
// a percent of one core.
func CPUFigure(of string, cpu, window time.Duration) Figure {
	if window <= 0 {
		return Figure{Name: SilentCPU, Of: of, Unread: noTime}
	}
	return Figure{Name: SilentCPU, Of: of, Value: 100 * cpu.Seconds() / window.Seconds(), Read: true}
}

// SumFigure is name's figure of of, the sum of name's figures of each of
// parts in figs. One of them unread, or not there, leaves the sum unread,
// saying which: a sum that left one out would read as a saving (R5).
func SumFigure(name, of string, figs []Figure, parts ...string) Figure {
	sum := Figure{Name: name, Of: of, Read: true}
	for _, part := range parts {
		i := slices.IndexFunc(figs, func(f Figure) bool { return f.Name == name && f.Of == part })
		switch {
		case i < 0:
			return Figure{Name: name, Of: of, Unread: part + " was not measured"}
		case !figs[i].Read:
			return Figure{Name: name, Of: of, Unread: part + ": " + figs[i].Unread}
		}
		sum.Value += figs[i].Value
	}
	return sum
}

// MeanFigures is the mean of each figure over reads, each read the same
// figures in the same order. One unread in any read is unread, with its why.
func MeanFigures(reads [][]Figure) []Figure {
	if len(reads) == 0 {
		return nil
	}
	out := slices.Clone(reads[0])
	for _, r := range reads[1:] {
		for i, f := range r {
			if out[i].Read && !f.Read {
				out[i] = f
			}
			out[i].Value += f.Value
		}
	}
	for i := range out {
		out[i].Value /= float64(len(reads))
		if !out[i].Read {
			out[i].Value = 0
		}
	}
	return out
}

//go:embed started.json
var startedFile []byte

// StartedLimits are the limits of the started budget's two windows, the
// busy one and the rest after it, each as SilentLimits are.
type StartedLimits struct {
	Busy SilentLimits `json:"busy"`
	Rest SilentLimits `json:"rest"`
}

// ReadStartedLimits is the limits in started.json, beside this file.
func ReadStartedLimits() (StartedLimits, error) {
	var l StartedLimits
	if err := json.Unmarshal(startedFile, &l); err != nil {
		return l, fmt.Errorf("perf: started.json: %w", err)
	}
	return l, nil
}
