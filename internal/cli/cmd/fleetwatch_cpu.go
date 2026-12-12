package cmd

// The watch's read of what each running agent's processes use of the CPU:
// the lead is told once when a seat's processes outside a `skein job` hold
// more cores than [watch] cpu_outside_job allows, and each seat's CPU seconds
// are put in the fleet's record as a sample event, which status reads back.

import (
	"context"
	"sort"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// cpuWatch is one watch's CPU reads, and when its seconds were last recorded.
type cpuWatch struct {
	w    watch.CPUWatch
	last time.Time
	told ui.Told
}

// round reads each running agent's tree and returns the findings for a seat
// over its limit. Nothing is found where the process table cannot be read
// (R9: it fails open), and the seat's reads say so as unread, never 0.
func (c *cpuWatch) round(ctx context.Context, fl *crew) []watch.Finding {
	procs, err := spec.WiredProcesses()
	if err != nil {
		c.told.Tell(con.Info, err, "the agents' CPU was not read: %s", "the agents' CPU is read again")
		return nil
	}
	table, err := procs.ReadTable()
	if err != nil {
		c.told.Tell(con.Info, err, "the agents' CPU was not read: %s", "the agents' CPU is read again")
		return nil
	}
	c.told.Tell(con.Info, nil, "", "the agents' CPU is read again")
	mc := machineOf(fl.Tree.Machine)
	pids, slotsUnread := jobs.HolderPIDs(fl.Dirs, fl.Roster.Project, mc.JobSlots())
	var seats []watch.Seat
	for name, o := range fl.World.Observed {
		if o.Dead || !o.State.Running() || o.OwnPID <= 0 {
			continue
		}
		seat := watch.Seat{Agent: name}
		if len(slotsUnread) > 0 {
			seat.Unread = "a job's slots were not read"
		}
		inJob := map[int]bool{}
		for _, h := range pids[name] {
			for _, p := range table.Tree(h) {
				inJob[p.PID] = true
			}
		}
		for _, p := range table.Tree(o.OwnPID) {
			seat.Procs = append(seat.Procs, watch.SeatProc{PID: p.PID, Start: p.Start, Name: p.Name, Used: p.Used, UsedRead: p.UsedRead, InJob: inJob[p.PID]})
		}
		seats = append(seats, seat)
	}
	sort.Slice(seats, func(i, j int) bool { return seats[i].Agent < seats[j].Agent })
	var limit watch.CPULimit
	if cores, minutes, ok := mc.CPUOutside(); ok {
		limit = watch.CPULimit{Cores: cores, Minutes: minutes}
	}
	now := fl.Now()
	found := c.w.Observe(now, seats, limit, func(agent string) (string, string, bool, bool) {
		a, ok := fl.Roster.Agent(agent)
		if !ok {
			return "", "", false, false
		}
		lead := a.Parent()
		if lead == formation.Operator {
			return a.Name, "", true, true
		}
		return a.Name, lead, false, true
	})
	c.record(ctx, fl, now)
	return found
}

// record puts each seat's CPU seconds since the last record in the fleet's
// events, engine.SampleEvery apart: a sample with no footprint, which the
// report's RAM peak passes over.
func (c *cpuWatch) record(ctx context.Context, fl *crew, now time.Time) {
	if !c.last.IsZero() && now.Sub(c.last) < engine.SampleEvery {
		return
	}
	spent := c.w.Take()
	first := c.last.IsZero()
	c.last = now
	if first {
		return // the first read only baselines
	}
	state := fl.Dirs.State
	names := make([]string, 0, len(spent))
	for n := range spent {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		e := spec.SpoolEvent{TS: now.UTC(), Project: fl.Roster.Project, Agent: n, Kind: spec.SpoolSample, Src: "engine",
			Data: map[string]any{engine.KeyCPU: spent[n].Total, engine.KeyCPUOutside: spent[n].Outside}}
		_ = spec.SpoolAppend(ctx, state, engineEvents(state), e) //nolint:errcheck // a lost sample is a gap in the ledger, and the next one is written
	}
}
