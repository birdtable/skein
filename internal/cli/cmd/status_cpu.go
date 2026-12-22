package cmd

// An agent's CPU seconds in status: read from the fleet's sample events,
// shown beside its model and account.

import (
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// markUsed sets what each agent was asked and what its day cost the machine:
// the questions it holds, the calls each deny rule refused it today, and its
// processes' CPU seconds over the last 12 hours. Reasons it could not read an
// agent's join the report's unread ones, never a 0.
func markUsed(d paths.Dirs, f *formation.Formation, r *StatusReport) {
	markAsked(f, r)
	r.Unread = append(r.Unread, observe.MarkDenied(d, f.Project, fleetNow(), r.Agents, func(a *AgentStatus) (string, *[]observe.Denial) { return a.Name, &a.Denied })...)
	r.Unread = append(r.Unread, observe.MarkCPU(d, f.Project, fleetNow(), r.Agents, func(a *AgentStatus) (string, **observe.CPUUsed) { return a.Name, &a.CPU })...)
}

// cpuWords is the CPU time an agent's processes used over the last 12 hours
// and how much of it ran outside a skein job, "" where none was read.
func (a AgentStatus) cpuWords() string {
	if a.CPU == nil {
		return ""
	}
	w := durationWords(time.Duration(a.CPU.Seconds * float64(time.Second)))
	if a.CPU.Outside > 0 {
		w += ", " + durationWords(time.Duration(a.CPU.Outside*float64(time.Second))) + " outside a job"
	}
	return w + " in " + strconv.Itoa(int(a.CPU.Window.Hours())) + "h"
}

// durationWords is d to the second below an hour and to the minute above.
func durationWords(d time.Duration) string {
	if d >= time.Hour {
		return d.Truncate(time.Minute).String()
	}
	return d.Truncate(time.Second).String()
}
