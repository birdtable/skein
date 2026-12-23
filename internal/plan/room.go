package plan

// Room for a start that waits: idle agents make
// room by parking, not by standing down, since a park costs seconds and a
// stand-down a push through the repo's gates. While a start waits on the
// cap, the machine, memory, its team's share or its kind's max, one agent
// idle at its prompt in the wait's scope is parked for it, and no more (this narrows a sweep that parked every one idle past its park_after,
// twelve for one start): the longest idle past its park_after, else the
// longest idle once it has been idle ParkFloor. The scope is the
// project for the cap, the machine and memory, the waiter's team for a share,
// its kind for a kind's max. A wait on the phase or an account has no room
// to make.
//
// A park takes a round or two to land: the parked agent's process runs on
// until it exits, its seat still counted, and its waiter still waits. Each
// park in flight is room already made for one waiter in its scope, so the
// next round parks nobody else for it. And the longest idle is parked
// at once only once it has been idle ParkFloor, so one between two turns of
// its lead's conversation is left to take the next.
//
// Never parked, and never stood down for idle_timeout: an agent with a live
// descendant (running, starting or queued under it), a top agent (one with
// no reports_to), one that holds or waits for a skein job's slot, and an
// adopted one. Never a session that is not idle at its prompt, nor one whose own session record says busy.

import (
	"fmt"
	"slices"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// DefaultParkAfter is park_after unset.
const DefaultParkAfter = 3 * time.Minute

// ParkFloor is how long the longest idle must have been idle to be parked
// at once for a waiter.
const ParkFloor = 30 * time.Second

// waitWords are the guards a park makes room for, as a reason says them.
var waitWords = map[string]string{
	spec.GuardCap: "the cap", spec.GuardMachine: "the machine cap", spec.GuardMemory: "memory",
	spec.GuardShare: "its team's share", spec.GuardKind: "its kind's max",
}

// inScope is whether parking c makes room for w, waiting on g.
func inScope(g string, w, c Agent) bool {
	switch g {
	case spec.GuardShare:
		return c.Team == w.Team
	case spec.GuardKind:
		return c.Kind == w.Kind
	}
	_, ok := waitWords[g]
	return ok
}

// kept is why a is never parked nor stood down idle, "" when it may be.
func kept(a Agent, o Observed, live map[string]string) string {
	switch {
	case a.Parent == "":
		return "a top agent (no reports_to)"
	case live[a.Name] != "":
		return live[a.Name]
	case o.Job != "":
		return o.Job
	case a.Adopted:
		return "imported"
	}
	return ""
}

// holds is why a is not stood down for being idle, "" when nothing
// holds it: the lead it reports to working. Its ticket is not read: the
// stand-down itself is refused over unsaved work in its folder (R3). Only keep reads it: a park for room
// keeps the worktree and the conversation, and a waiter's seat is worth more
// than an idle engineer's.
func holds(a Agent, w World, byName map[string]Agent) string {
	if lead, ok := byName[a.Parent]; ok {
		if lo := w.Observed[lead.Name]; lo.Held && !lo.Dead && lo.State == contract.Working {
			return lead.Name + ", which it reports to, is working"
		}
	}
	return ""
}

// lives is, for each agent with a live descendant, which one and how: one
// that runs, starts, or is queued or waiting in p.
func lives(p *Plan, w World, byName map[string]Agent) map[string]string {
	doing := map[string]string{}
	for _, act := range p.Actions {
		switch {
		case act.Starts():
			doing[act.Agent] = "starting"
		case act.Do == Queued || act.Do == Wait:
			doing[act.Agent] = "queued"
		}
	}
	out := map[string]string{}
	for _, a := range w.Agents {
		o := w.Observed[a.Name]
		how := doing[a.Name]
		if how == "" && (o.Held && !o.Dead || o.Adopted || !o.Dead && o.State.Running()) {
			how = "running"
		}
		if how == "" {
			continue
		}
		seen := map[string]bool{}
		for up := a.Parent; up != "" && !seen[up]; up = byName[up].Parent {
			seen[up] = true
			if out[up] == "" {
				out[up] = fmt.Sprintf("%s under it is %s", a.Name, how)
			}
		}
	}
	return out
}

// keep takes back an idle_timeout stand-down of an agent kept: the
// first ask only, since one already asked is settling. The close of an
// agent a stop holds down is the person's, never taken back.
func keep(p *Plan, w World, byName map[string]Agent) {
	live := lives(p, w, byName)
	for i, act := range p.Actions {
		a := byName[act.Agent]
		if act.Do != Sleep || a.Asleep || a.Stopped != "" || !w.Observed[a.Name].Held || w.Observed[a.Name].Dead {
			continue
		}
		why := kept(a, w.Observed[a.Name], live)
		if why == "" {
			why = holds(a, w, byName)
		}
		if why != "" {
			p.Actions[i].Do = Leave
			p.Actions[i].Reason = "running, idle past its idle_timeout, and kept up: " + why
		}
	}
}

// room parks idle agents for the starts that wait on room.
func room(p *Plan, w World, byName map[string]Agent, now time.Time) {
	type waiter struct {
		agent Agent
		guard string
	}
	var waiters []waiter
	for _, act := range p.Actions {
		if _, ok := waitWords[act.Guard]; ok && act.Do == Queued {
			waiters = append(waiters, waiter{byName[act.Agent], act.Guard})
		}
	}
	if len(waiters) == 0 {
		return
	}
	live := lives(p, w, byName)
	var cands, landing []int
	for i, act := range p.Actions {
		a, o := byName[act.Agent], w.Observed[act.Agent]
		switch {
		case a.Parked && o.Held && !o.Dead:
			landing = append(landing, i)
			continue
		case act.Do != Leave || !o.Held || o.Dead || o.State != contract.Idle || o.IdleSince.IsZero() || o.Busy ||
			a.Instance || a.Asleep || a.Parked || a.WithYou != "" || a.Effective.ParkAfter == formation.Never || kept(a, o, live) != "":
			continue
		}
		cands = append(cands, i)
	}
	// Longest idle first.
	slices.SortStableFunc(cands, func(x, y int) int {
		return w.Observed[p.Actions[x].Agent].idleFrom().Compare(w.Observed[p.Actions[y].Agent].idleFrom())
	})
	park := func(i int, why string) {
		p.Actions[i].Do, p.Actions[i].Reason = Park, why
		cands = slices.DeleteFunc(cands, func(c int) bool { return c == i })
	}
	idle := func(i int) time.Duration { return now.Sub(w.Observed[p.Actions[i].Agent].idleFrom()) }
	pastAfter := func(i int) (time.Duration, bool) {
		after, ok := DefaultParkAfter, true
		if a := byName[p.Actions[i].Agent]; a.Effective.ParkAfter != "" {
			after, ok = formation.ParseDuration(a.Effective.ParkAfter)
		}
		return after, ok && idle(i) >= after
	}
	for _, wt := range waiters {
		if j := slices.IndexFunc(landing, func(i int) bool { return inScope(wt.guard, wt.agent, byName[p.Actions[i].Agent]) }); j >= 0 {
			landing = slices.Delete(landing, j, j+1)
			continue
		}
		in := func(i int) bool { return inScope(wt.guard, wt.agent, byName[p.Actions[i].Agent]) }
		if j := slices.IndexFunc(cands, func(i int) bool { _, past := pastAfter(i); return past && in(i) }); j >= 0 {
			i := cands[j]
			after, _ := pastAfter(i)
			park(i, fmt.Sprintf("idle %s at its prompt, past its park_after of %s, and %s waits on %s: pauses it to make room",
				idle(i).Round(time.Second), after, wt.agent.Name, waitWords[wt.guard]))
			continue
		}
		if j := slices.IndexFunc(cands, func(i int) bool { return idle(i) >= ParkFloor && in(i) }); j >= 0 {
			i := cands[j]
			park(i, fmt.Sprintf("idle %s at its prompt, the longest, and %s waits on %s: pauses it to make room",
				idle(i).Round(time.Second), wt.agent.Name, waitWords[wt.guard]))
			continue
		}
		parkDue(p, w, cands, in, wt.agent.Name, now)
	}
}

// parkDue is when the first of cands in scope becomes parkable for
// waiter's start, which no candidate could take this round: idle ParkFloor
// at its prompt. It is kept in p's due, so the park waits for that time and
// not for the next safety round. A time not after now is none: a candidate
// past the floor that room did not park is held by something no clock lifts.
func parkDue(p *Plan, w World, cands []int, in func(int) bool, waiter string, now time.Time) {
	var at time.Time
	var agent string
	for _, i := range cands {
		if !in(i) {
			continue
		}
		if t := w.Observed[p.Actions[i].Agent].idleFrom().Add(ParkFloor); t.After(now) && (at.IsZero() || t.Before(at)) {
			at, agent = t, p.Actions[i].Agent
		}
	}
	if !at.IsZero() {
		p.due = append(p.due, Due{Agent: agent, Rule: spec.ClockPark, At: at, Why: "an idle agent becomes parkable for " + waiter + "'s start"})
	}
}
