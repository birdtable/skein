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
	held, err := holdsOf(fl.Dirs, fl.Roster.Project).Liftable(agents) //nolint:contextcheck // the holds' calls bound their own wait
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the stops that hold agents down: %v", err))
	}
	if len(held) == 0 {
		return 0
	}
	door := commandDoor(fl)
	if door == nil {
		return releaseStopped(fl, agents) //nolint:contextcheck // no rounds run where no Engine does; the holds' calls bound their own wait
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

// upHolds readies up --apply's release of every stop's hold. Where the
// Engine's worker takes the up, the caller lifts none: it names the held
// agents in args and plans them as lifted, and the worker plans the same
// and lifts those in the fleet's turn once its plan matched the caller's
// (liftHandedOn), so no round starts one between the lift and the up's own
// starts and moves the plan. A stop made after the hand-off is not named,
// and stands. With no Engine they are lifted here.
func upHolds(ctx context.Context, fl *crew, args map[string]string) int {
	if a := act.Load(); a != nil {
		fl.Lifts = lifts(a.args[argAgents])
		return 0
	}
	if commandDoor(fl) == nil {
		return liftHolds(ctx, fl, nil)
	}
	held, err := holdsOf(fl.Dirs, fl.Roster.Project).Liftable(nil) //nolint:contextcheck // the holds' calls bound their own wait
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the stops that hold agents down: %v", err))
	}
	args[argAgents] = strings.Join(held, ",")
	fl.Lifts = lifts(args[argAgents])
	return 0
}

// lifts is the agents named, comma-separated, as loop.Crew's Lifts: never
// nil, so a plan made with none named lifts none.
func lifts(named string) map[string]bool {
	m := map[string]bool{}
	for n := range strings.SplitSeq(named, ",") {
		if n != "" {
			m[n] = true
		}
	}
	return m
}

// liftHandedOn lifts, in the worker, the holds its caller's up named
// (upHolds); elsewhere, and where it named none, it lifts nothing.
func liftHandedOn(fl *crew) int {
	a := act.Load()
	if a == nil || a.args[argAgents] == "" {
		return 0
	}
	return releaseStopped(fl, strings.Split(a.args[argAgents], ","))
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

// liftFromArgs is the worker's release, from its Command's args against
// the roster at file. The fleet's one writer keeps it apart from a stop
// at once, and a round under way reads a hold it lifts as still held,
// leaving the start to the next.
func liftFromArgs(_ context.Context, file string, args map[string]string) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	fl, code := openFleetQuiet(d, file) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if fl == nil {
		return code
	}
	var agents []string
	if args[argAgents] != "" {
		agents = strings.Split(args[argAgents], ",")
	}
	return releaseStopped(fl, agents) //nolint:contextcheck // the holds' lock bounds its own wait
}

// lifted says line, a release made: to the caller, in the worker.
func lifted(line string) {
	if act.Load() != nil {
		tell(spec.EngineActionDone, line, "")
		return
	}
	con.Change("%s", line)
}
