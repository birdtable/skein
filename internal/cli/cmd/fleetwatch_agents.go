package cmd

// A round woken by events that name their agents: it reads those agents,
// plans with the rest as the round before had them, and acts on none it has
// not read. The whole fleet is read at the first round, at the safety round
// and wherever an event is no one agent's.

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/readings"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// readNow is whether the round read agent: every agent where it read the
// whole fleet.
func (fl *crew) readNow(agent string) bool {
	return len(fl.of) == 0 || slices.Contains(fl.of, agent)
}

// planAgents is planRound for a wake of names: the fleet of the round
// before, was, with names read again, and its plan, made before the turn
// and, where a command applied something meanwhile, again in it with that
// command's agents read too. ok is false, with no turn held, where the
// fleet is to be read whole: no names, a roster that moved, or a last round
// that can't stand in for the rest.
func planAgents(ctx context.Context, was *crew, names []string, turn func() (release func())) (fl *crew, p plan.Plan, release func(), ok bool) {
	if len(names) == 0 || was.ReadAt.IsZero() {
		return nil, p, nil, false
	}
	from := time.Now()
	next := reread(ctx, was)
	next.takeLedger()
	if fl, p, ok = planNamed(ctx, was, next, names, nil); !ok {
		return nil, p, nil, false
	}
	release = turn()
	if now, moved := fl.movedInTurn(); moved {
		more, one := movers(fl.Mark, now)
		// no names: only lines no round reads moved, so the plan stands, and a
		// read of no agent would be read as one of the whole fleet
		if one && len(more) > 0 {
			next = reread(ctx, fl)
			next.ledger = &now
			fl, p, ok = planNamed(ctx, fl, next, more, fl.of)
		}
		if !one || !ok {
			release()
			return nil, p, nil, false
		}
	}
	planStep("place", func() { place(ctx, fl, &p) })
	planStep("home writes", func() { p.Warnings = append(p.Warnings, fl.homeWrites(ctx, p)...) })
	planStep("beside", func() { p.Warnings = append(p.Warnings, fl.beside(ctx, p)...) })
	planStep("acting as", func() { p.Warnings = append(p.Warnings, fl.actingAs(ctx, p)...) })
	p.Warnings = append(p.Warnings, fl.renamedDenies()...)
	planStep("notes", func() { p.Notes = append(fl.runtimeNotes(), fl.hooksNote()...) })
	p.Warnings = append(p.Warnings, ownPluginStarts(fl.Dirs, p)...)
	fl.keepReading(ctx, from)
	return fl, p, release, true
}

// planNamed is next with names read and the rest was's, and its plan. An
// agent the plan would start, stop or park and that is not read yet is read
// first and the plan made again: a belief of the round before is never
// acted on. already is the agents this round read before names.
func planNamed(ctx context.Context, was, next *crew, names, already []string) (*crew, plan.Plan, bool) {
	for {
		end := runcost.Trace("step agents read")
		ok := next.readAgents(ctx, was, names, already)
		end()
		if !ok {
			return nil, plan.Plan{}, false
		}
		p := plan.Make(ctx, next.World, next.guards(), next.Now())
		if p.Unread != "" {
			return nil, p, false
		}
		names = nil
		for _, a := range p.Actions {
			if a.Acts() && !next.readNow(a.Agent) && !slices.Contains(names, a.Agent) {
				names = append(names, a.Agent)
			}
		}
		if len(names) == 0 {
			return next, p, true
		}
		already = next.of
		was, next = next, reread(ctx, next)
		next.ledger = was.ledger
	}
}

// movers are the agents of the lines now holds past mark that a round reads
// (plan.Reads), each once, and false where one is the fleet's own or the
// lines can't be read.
func movers(mark plan.Mark, now ledger.Taken) ([]string, bool) {
	lines, _, ok := mark.Lines()
	tail, total, _, err := held(now)(lines)
	if !ok || err != nil || total < lines {
		return nil, false
	}
	var names []string
	for _, l := range tail {
		if _, reads := plan.Reads(spec.Moved{Table: spec.MovedLedger, Agent: l.Agent, What: l.Action}); !reads {
			continue
		}
		if l.Agent == "" {
			return nil, false
		}
		if !slices.Contains(names, l.Agent) {
			names = append(names, l.Agent)
		}
	}
	return names, true
}

// keepReading keeps what fl read of some agents for the commands between
// rounds and for the Engine, as readAndPut does a whole read's, dated by
// its oldest reading: the last whole one. from is when this round's began.
func (fl *crew) keepReading(ctx context.Context, from time.Time) {
	fl.KeepRead()
	if world, ok := fl.Snapshot(fl.ReadAt, fl.Mark); ok {
		fl.turns.whole(ctx, readings.Whole(fl.Roster.Project, fl.ReadAt, fl.report, world), from, fl.readNow)
	}
	fl.showRound(ctx, from)
}

// printRound is printPlanSince for fl's round: one of some agents says
// nothing of the rest, so what was told of them stays told.
func (fl *crew) printRound(p plan.Plan, before map[string]bool) map[string]bool {
	now := printPlanSince(fl.out(), p, before)
	if len(fl.of) > 0 {
		maps.Copy(now, before)
	}
	return now
}
