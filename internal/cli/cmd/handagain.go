package cmd

// A command's plan handed to the Engine's worker, and up's handed again
// where a round of the fleet's own moved the fleet first.

import (
	"context"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// upTries is how many times up hands its plan on while the fleet's own
// rounds move it.
const upTries = 3

// movedWords is the worker's refusal of a plan the fleet has moved from.
const movedWords = "the fleet moved since this plan, so nothing was applied: run it again"

// handAs is handOrApply for c, its command, args and caller: the agent
// that runs the command, "" for a person. An up the worker answers moved
// plans again and hands on what is left (replanned).
func handAs(ctx context.Context, fl *crew, c spec.EngineCommand, keep plan.Plan, apply func() int) int {
	if a := act.Load(); a != nil {
		if keep.Digest() == a.digest {
			return liftThen(fl, apply) //nolint:contextcheck // the holds' calls bound their own wait
		}
		a.moved = true
		return ending.As(ending.NotReady, ui.End(ui.Refused(movedWords)))
	}
	door := commandDoor(fl)
	if door == nil {
		return apply()
	}
	shown := keep
	for try := 1; ; try++ {
		c.Args[argConfig], c.Args[argRuntimeHome], c.Args[argHolds] = fl.Dirs.Config, runtimeHome(fl.Dirs.Home), fl.HoldsArg()
		c.Fleet, c.File, c.Plan = fl.Roster.Project, rosterPath(fl.Roster), keep.Digest()
		done, handed, err := handUp(ctx, fl, door, c, len(keep.Actions))
		if handed != enginecmd.Done {
			return undone(handed, err, "the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows what runs")
		}
		if len(done.Replan) == 0 || c.Command != names.Up || try == upTries {
			return applied(done)
		}
		next, ok := replanned(ctx, fl, shown)
		if !ok || next.Digest() == keep.Digest() { // what moved it is nothing this plan reads, a roster edit say
			return applied(done)
		}
		con.Info("%s", con.Note("the fleet moved since this plan, a round of its own doing part of it: handing on what is left"))
		keep = next
	}
}

// replanned is up's plan made again, with its moves, and whether each
// action of it that acts is one the plan shown named: what a round of the
// fleet's own left of it. Any other is never handed on unseen (R1).
func replanned(ctx context.Context, fl *crew, shown plan.Plan) (plan.Plan, bool) {
	p, code := planFor(ctx, fl)
	if code != 0 {
		return p, false
	}
	next := withMoves(p, fl.moves(ctx))
	return next, within(next, shown)
}

// within is whether every action of next but a leave is one of shown's,
// each once.
func within(next, shown plan.Plan) bool {
	left := map[string]int{}
	for _, a := range shown.Actions {
		left[a.Agent+"\x00"+a.Do]++
	}
	for _, a := range next.Actions {
		k := a.Agent + "\x00" + a.Do
		if a.Do == plan.Leave {
			continue
		}
		if left[k] == 0 {
			return false
		}
		left[k]--
	}
	return true
}

// replanWords is replan's first line ahead of a refusal's words, "" for
// none: why a Command its worker answered moved did nothing.
func replanWords(replan []string) string {
	if len(replan) == 0 {
		return ""
	}
	return replan[0] + "; "
}
