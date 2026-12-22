package statusread

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// stepsSaid is how many of a round's steps the cost line names, the
// longest first.
const stepsSaid = 3

// Cost is what a fleet's Engine worker spent on its last rounds, as it told
// the Engine: how many rounds over how long, the share of a core their CPU
// took over that span (nil where a round's CPU was unread), and a round's
// mean wall time, step times and bytes allocated, and the burst the mean
// hides: the worst round's wall time and CPU, and the p90 of the wall times,
// over the same rounds.
type Cost struct {
	Rounds     int                    `json:"rounds"`
	Over       time.Duration          `json:"over"`
	CoreShare  *float64               `json:"coreShare,omitempty"`
	RoundMS    float64                `json:"roundMs"`
	Steps      []spec.EngineRoundStep `json:"steps"`
	AllocBytes int64                  `json:"allocBytes"`
	WorstMS    float64                `json:"worstMs"`
	WorstCPUMS *float64               `json:"worstCpuMs,omitempty"`
	P90MS      float64                `json:"p90Ms"`
	// Children is the processes a round started, on average.
	Children float64 `json:"children"`
	// Shared is a loop's inside the Engine: the CPU, the bytes and the
	// processes are all the Engine's over its rounds, other fleets' and the
	// tool calls' among them, so the fleet's own are at most these.
	Shared bool `json:"shared,omitempty"`
}

// CostOf is rounds' cost, oldest first as the worker keeps them, read at
// now: nil where there are none. The span runs from the first round's start
// to now, so a worker that has gone quiet reads as a small share, never as
// its busiest minute.
func CostOf(rounds []spec.EngineRound, now time.Time) *Cost {
	if len(rounds) == 0 {
		return nil
	}
	first := rounds[0].At.Add(-time.Duration(rounds[0].WallMS * float64(time.Millisecond)))
	c := &Cost{Rounds: len(rounds), Over: max(now.Sub(first), 0)}
	var wall, cpu float64
	var alloc, forks int64
	cpuRead := true
	var worstCPU float64
	walls := make([]float64, 0, len(rounds))
	steps := map[string]float64{}
	for _, r := range rounds {
		wall += r.WallMS
		walls = append(walls, r.WallMS)
		alloc += r.AllocBytes
		forks += r.Children
		if r.CPUMS == nil {
			cpuRead = false
		} else {
			cpu += *r.CPUMS
			worstCPU = max(worstCPU, *r.CPUMS)
		}
		for _, s := range r.Steps {
			steps[s.Step] += s.MS
		}
	}
	n := float64(len(rounds))
	c.RoundMS, c.AllocBytes, c.Children = wall/n, alloc/int64(len(rounds)), float64(forks)/n
	slices.Sort(walls)
	c.WorstMS = walls[len(walls)-1]
	// Nearest rank: the smallest wall time that 90% of the rounds are at or under.
	c.P90MS = walls[(len(walls)*9+9)/10-1]
	if cpuRead {
		c.WorstCPUMS = &worstCPU
	}
	if cpuRead && c.Over > 0 {
		share := cpu / float64(c.Over.Milliseconds())
		c.CoreShare = &share
	}
	c.Steps = []spec.EngineRoundStep{}
	for name, ms := range steps {
		c.Steps = append(c.Steps, spec.EngineRoundStep{Step: name, MS: ms / n})
	}
	slices.SortFunc(c.Steps, func(a, b spec.EngineRoundStep) int {
		return cmp.Or(cmp.Compare(b.MS, a.MS), cmp.Compare(a.Step, b.Step))
	})
	return c
}

// Said is c as status's line: "14 rounds in 10m0s, 6% of a core; a round
// 210 ms (reading 120, feed 40, apply 30), 2.0 MB allocated, 3 processes
// started; worst round 220 ms with 18000 ms cpu, p90 220 ms". A worst round
// whose CPU any round left unread says "cpu unread", never a smaller figure
// (R5). A loop's says whose its counts are (Shared).
func (c Cost) Said() string {
	share := "cpu unread"
	if c.CoreShare != nil {
		share = fmt.Sprintf("%.0f%% of a core", *c.CoreShare*100)
	}
	var steps []string
	for _, s := range c.Steps[:min(len(c.Steps), stepsSaid)] {
		steps = append(steps, fmt.Sprintf("%s %.0f", s.Step, s.MS))
	}
	inSteps := ""
	if len(steps) > 0 {
		inSteps = " (" + strings.Join(steps, ", ") + ")"
	}
	worstCPU := "cpu unread"
	if c.WorstCPUMS != nil {
		worstCPU = fmt.Sprintf("%.0f ms cpu", *c.WorstCPUMS)
	}
	whose := ""
	if c.Shared {
		whose = "; cpu, bytes and processes are the whole Engine's"
	}
	return fmt.Sprintf("%d %s in %s, %s; a round %.0f ms%s, %s allocated, %s started; worst round %.0f ms with %s, p90 %.0f ms%s",
		c.Rounds, plural(c.Rounds, "round", "rounds"), c.Over.Round(time.Second), share, c.RoundMS, inSteps, bytesSaid(c.AllocBytes), processesSaid(c.Children),
		c.WorstMS, worstCPU, c.P90MS, whose)
}

// processesSaid is n processes a round, whole where it is whole: "no
// process", "1 process", "2.5 processes".
func processesSaid(n float64) string {
	switch {
	case n == 0:
		return "no process"
	case n == 1:
		return "1 process"
	case n == float64(int64(n)):
		return fmt.Sprintf("%d processes", int64(n))
	}
	return fmt.Sprintf("%.1f processes", n)
}

// plural is one or many by n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// bytesSaid is n bytes in the largest unit that keeps it at or above 1.
func bytesSaid(n int64) string {
	const k = 1024
	switch {
	case n >= k*k*k:
		return fmt.Sprintf("%.1f GB", float64(n)/(k*k*k))
	case n >= k*k:
		return fmt.Sprintf("%.1f MB", float64(n)/(k*k))
	case n >= k:
		return fmt.Sprintf("%.1f KB", float64(n)/k)
	}
	return fmt.Sprintf("%d B", n)
}
