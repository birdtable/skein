package cmd

// park's apply through the Engine: the command reads that the agent is
// idle at its prompt and says it would close it; the fleet's worker parks
// it as the caller, in the fleet's turn, reading it idle at its prompt
// again as it closes it, never mid turn.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// parkPlan is a park of name, as its digest reads it.
func parkPlan(project, name string) plan.Plan {
	return plan.Plan{Project: project, Actions: []plan.Action{{Agent: name, Do: plan.Park}}}
}

// parkHanded is park's end where the command ends here: a dry run's, or
// the Engine's worker's park, unsaid where quiet; false where the command
// parks name itself, in the worker.
func parkHanded(ctx context.Context, fl *crew, name string, quiet bool, wait time.Duration) (int, bool) {
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing closed", applyLine(names.Expand(names.Tool+" {park} "+name+" --apply")))), true
	}
	keep := parkPlan(fl.Roster.Project, name)
	if a := commandOf(ctx); a != nil {
		if keep.Digest() == a.digest {
			return 0, false
		}
		a.moved = true
		return ending.As(ending.NotReady, ui.End(ui.Refused("the fleet moved since this plan, so nothing was applied: run it again").Because(reasons.CauseFleetMoved))), true
	}
	door, ctx := commandDoor(ctx, fl), handWaiting(ctx, fl, wait)
	if door == nil {
		return 0, false
	}
	c := spec.EngineCommand{Command: names.VerbPark, Caller: agentEnv(), Plan: keep.Digest(), Fleet: fl.Roster.Project, File: rosterPath(fl.Roster),
		Args: map[string]string{"agent": name, argWait: parkWaitArg(wait), argConfig: fl.Dirs.Config, argRuntimeHome: runtimeHome(ctx, fl.Dirs.Home)}}
	done, handed, err := handUp(ctx, fl, door, c, 1)
	switch handed {
	case enginecmd.Untaken:
		return tookNone(err), true
	case enginecmd.NoWorker:
		return engineDown(err), true
	case enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		return ending.As(ending.NotReady, ui.End(ui.Refused("the Engine took this and has not said it is done, and its worker goes on: it parks "+name+" once it is idle at its prompt, or leaves it running and says why. "+names.Expand(names.Tool+" {status}")+" shows whether it is parked; --wait 5m waits for the answer").Because(sentCause(err)))), true
	case enginecmd.Done:
	}
	return quietApplied(quiet, done), true
}

// parkFromArgs is park's options from a Command's args.
func parkFromArgs(ctx context.Context, file string, args map[string]string) int {
	return Park(ctx, parkOptionsFrom(file, args))
}
