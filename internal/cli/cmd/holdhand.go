package cmd

// start's and up's release of the stop holds is the Engine's worker's, in
// the Command that starts: the command writes no hold itself, no round
// starts a released agent before the Command's own starts, and a stop sent
// after it stands.

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// lifeLift is the Command that releases stop holds, as a caller of an
// earlier release hands it on.
const lifeLift = "lift-holds"

// argHolds names the holds a caller's up or start lifts (loop.Crew.Lifts).
const argHolds = "holds"

// liftHolds readies the release of agents' stop holds, every person's stop
// when nil: lifted here with no Engine, else named for the worker, which
// lifts them in the fleet's turn (liftThen; loop.Crew.Lifts says why).
func liftHolds(_ context.Context, fl *crew, agents []string) int {
	if a := act.Load(); a != nil {
		fl.LiftNamed(a.args[argHolds])
		return 0
	}
	held, err := holdsOf(fl.Dirs, fl.Roster.Project).Liftable(agents) //nolint:contextcheck // the holds' calls bound their own wait
	switch {
	case err != nil:
		return ending.As(ending.Failed, ui.Die("could not read the stops that hold agents down: %v", err))
	case len(held) > 0 && commandDoor(fl) == nil:
		return releaseStopped(fl, agents) //nolint:contextcheck // no rounds run where no Engine does; the holds' calls bound their own wait
	case len(held) > 0:
		fl.Lifts = held
	}
	return 0
}

// liftThen is apply in the worker, the holds its Command named lifted first.
func liftThen(fl *crew, apply func() int) int {
	switch still, err := fl.StillLifted(holdsOf(fl.Dirs, fl.Roster.Project)); {
	case err != nil:
		return ending.As(ending.Failed, ui.Die("could not read the stops that hold agents down: %v", err))
	case len(still) > 0:
		if code := releaseStopped(fl, still); code != 0 {
			return code
		}
	}
	return apply()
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
