package cmd

// park's apply through the Engine: the command reads that the agent is
// idle at its prompt and says it would close it; the fleet's worker parks
// it as the caller, under the round lock, reading it idle at its prompt
// again as it closes it, never mid turn.

import (
	"context"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// parkPlan is a park of name, as its digest reads it.
func parkPlan(project, name string) plan.Plan {
	return plan.Plan{Project: project, Actions: []plan.Action{{Agent: name, Do: plan.Park}}}
}

// parkHanded is park's end where the command ends here: a dry run's, or
// the Engine's worker's park; false where the command parks name itself,
// in the worker or where the Engine took nothing.
func parkHanded(ctx context.Context, fl *crew, name string) (int, bool) {
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing closed", applyLine(names.Expand(names.Tool+" {park} "+name+" --apply")))), true
	}
	keep := parkPlan(fl.Roster.Project, name)
	if a := act.Load(); a != nil {
		if enginecmd.Digest(keep) == a.digest {
			return 0, false
		}
		a.moved = true
		return ending.As(ending.NotReady, ui.End(ui.Refused("the fleet moved since this plan, so nothing was applied: run it again"))), true
	}
	door := commandDoor(fl)
	if door == nil {
		return 0, false
	}
	c := spec.EngineCommand{Command: names.Park, Caller: agentEnv(), Plan: enginecmd.Digest(keep), Fleet: fl.Roster.Project, File: rosterPath(fl.Roster),
		Args: map[string]string{"agent": name, argConfig: fl.Dirs.Config, argClaudeHome: claudeHomeEnv()}}
	done, handed, err := enginecmd.Hand(ctx, door, c, fleetNow, spec.EngineCommandBound, letRoundGo)
	switch handed {
	case enginecmd.NoWorker:
		con.Info("%s", con.Note("the Engine runs no worker for "+fl.Roster.Project+", so this command parks "+name+" itself"))
		return 0, false
	case enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		return ending.As(ending.NotReady, ui.End(ui.Refused("the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows whether "+name+" is parked"))), true
	case enginecmd.Done:
	}
	if done.Declined != "" {
		fl.round(ctx)
		con.Info("%s", con.Note("the Engine's worker took nothing: "+done.Declined+", so this command parks "+name+" itself"))
		return 0, false
	}
	return applied(done), true
}

// parkFromArgs is park's options from a Command's args.
func parkFromArgs(ctx context.Context, file string, args map[string]string) int {
	return Park(ctx, ParkOptions{File: file, Name: args["agent"]})
}
