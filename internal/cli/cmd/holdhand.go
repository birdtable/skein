package cmd

// start's and up's release of the stop holds is the Engine's worker's: one
// Command, handed on before the plan is made, so the command writes no hold
// itself, and a stop sent after it stands.

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// lifeLift is the Command that releases stop holds.
const lifeLift = "lift-holds"

// liftHolds releases agents' stop holds, every person's stop when nil,
// through the Engine's worker, started where it is down, or here where the
// project has no Engine. Nothing is handed on where no hold would go, and
// the worker's own start and up release none: their caller did.
func liftHolds(ctx context.Context, fl *crew, agents []string) int {
	if act.Load() != nil {
		return 0
	}
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	var held []string
	if err == nil {
		held, err = plan.Liftable(path, agents)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the stops that hold agents down: %v", err))
	}
	if len(held) == 0 {
		return 0
	}
	door := commandDoor(fl)
	if door == nil {
		return liftOwn(ctx, fl, agents)
	}
	keep := plan.Plan{}
	for _, name := range held {
		keep.Actions = append(keep.Actions, plan.Action{Agent: name, Do: "lift"})
	}
	c := spec.EngineCommand{Command: lifeLift, Plan: keep.Digest(), Caller: agentEnv(), Fleet: fl.Roster.Project, File: rosterPath(fl.Roster),
		Args: map[string]string{argAgents: strings.Join(agents, ","), argConfig: fl.Dirs.Config, argRuntimeHome: runtimeHome(fl.Dirs.Home)}}
	done, handed, err := handUp(ctx, fl, door, c, 1)
	if handed != enginecmd.Done {
		return undone(handed, err, "the Engine took the release of the stop holds and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows who is held")
	}
	if done.Code != 0 {
		return applied(done)
	}
	for _, x := range done.Actions {
		con.Change("%s", x.Action)
	}
	return 0
}

// undone is a command's end where its Command is not done, as handed
// and err say; unsaid refuses one the Engine took and has not answered.
func undone(handed enginecmd.Handed, err error, unsaid string) int {
	switch handed {
	case enginecmd.Untaken:
		return tookNone(err)
	case enginecmd.NoWorker:
		return engineDown(err)
	case enginecmd.NotAnswered, enginecmd.Done:
	}
	if err != nil {
		ui.Warn("the Engine: %v", err)
	}
	return ending.As(ending.NotReady, ui.End(ui.Refused(unsaid)))
}

// liftOwn is releaseStopped between rounds: the worker's, and the
// command's where the project has no Engine.
func liftOwn(ctx context.Context, fl *crew, agents []string) int {
	round := oneRound(ctx, fl.Dirs, fl.Roster.Project)
	defer round.Release() //nolint:errcheck // the lock goes with the process anyway
	return releaseStopped(fl, agents)
}

// liftFromArgs is the worker's release, from its Command's args against
// the roster at file.
func liftFromArgs(ctx context.Context, file string, args map[string]string) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	fl, code := openFleetQuiet(d, file)
	if fl == nil {
		return code
	}
	var agents []string
	if args[argAgents] != "" {
		agents = strings.Split(args[argAgents], ",")
	}
	return liftOwn(ctx, fl, agents)
}

// lifted says line, a release made: to the caller, in the worker.
func lifted(line string) {
	if act.Load() != nil {
		tell(spec.EngineActionDone, line, "")
		return
	}
	con.Change("%s", line)
}
