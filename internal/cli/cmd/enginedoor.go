package cmd

// skein-engine's socket from a person's command: up and start find the
// Engine up as they open the fleet, and start its unit where it does not
// answer, saying so (what owns the fleet from then on is lookafter.go's). Up and
// start refuse to apply what they could not
// start or read (R4). A dry run sends and starts nothing (R1); an agent's
// command, the Engine's own worker and the hook never start it.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineDoor is the client of skein-engine's socket in a state folder, as
// cmd/skein wires it; nil asks no engine.
var EngineDoor func(state string) spec.EngineDoor //nolint:gochecknoglobals // the binary's wiring, as Service

// ownRound is what up and start do where the Engine's answer is unread.
const ownRound = "nothing is applied"

// upsFleet is up's fleet, opened as openFleetOn opens it. A person's up
// finds the Engine up (wakeEngine).
func upsFleet(ctx context.Context, o PlanOptions) (*crew, int) {
	fl, code := openFleetOn(ctx, o.File, o.Account)
	if fl != nil {
		return woken(ctx, fl)
	}
	return fl, code
}

// startsFleet is start's fleet, opened as openFleetOn opens it. A person's
// start finds the Engine up (wakeEngine).
func startsFleet(ctx context.Context, o StartOptions) (*crew, int) {
	fl, code := openFleetOn(ctx, o.File, o.Account)
	if fl != nil {
		return woken(ctx, fl)
	}
	return fl, code
}

// woken is fl once the Engine answers it (wakeEngine), and a refusal, not
// ready, where it is down and could not be started, or unread at an apply
// (R4): applied beside a worker mid round, it would start an agent twice.
func woken(ctx context.Context, fl *crew) (*crew, int) {
	door, unread, down := wakeEngine(ctx, fl.Dirs, fl.Roster.Project)
	if unread && !con.DryRun() {
		down = errors.New("the Engine's answer could not be read, and an apply goes only through it")
	}
	if down != nil {
		return nil, ending.As(ending.NotReady, ui.End(ui.Refused("nothing was done: "+down.Error()).Because(engineCause(down))))
	}
	fl.Unread = unread
	// a dry run's Engine, down, is one the run itself starts
	fl.LedgerLater = door == nil && !unread && con.DryRun() && personsDoor(ctx, fl.Dirs, fl.Roster.Project) != nil
	return fl, 0
}

// personsDoor is the Engine's client for a person's command on project,
// nil for an agent's, the Engine's worker for it, or where none is wired.
func personsDoor(ctx context.Context, d paths.Dirs, project string) spec.EngineDoor {
	return doorFor(ctx, d, project, agentEnv())
}

// doorFor is personsDoor with agent, the command's SKEIN_AGENT, read.
func doorFor(ctx context.Context, d paths.Dirs, project, agent string) spec.EngineDoor {
	if EngineDoor == nil || d.State == "" || agent != "" || underService(ctx, project) {
		return nil
	}
	return EngineDoor(d.State)
}

// wakeEngine is the Engine's client once it answers: where it does not, it
// is started (bringUp), which a dry run says it would do. down is why it is
// not up, a refusal's words; an answer not read is said, with what the command
// does then (ownRound), and is unread. nil where it does not answer.
func wakeEngine(ctx context.Context, d paths.Dirs, project string) (_ spec.EngineDoor, unread bool, down error) {
	door := personsDoor(ctx, d, project)
	if door == nil {
		return nil, false, nil
	}
	err := door.Up(ctx)
	switch {
	case err == nil:
		return door, false, nil
	case !errors.Is(err, spec.ErrEngineDown):
		con.Info("%s", con.Attn("the Engine could not be read, so "+ownRound+": "+err.Error()))
		return nil, true, nil
	case con.DryRun():
		if label := loadedUnit(ctx); label != "" {
			con.Change("start %s  the Engine, which does not answer on its socket", label)
			return nil, false, nil
		}
		con.Change("start the Engine  it does not answer on its socket, as %s does", names.Tool+" "+names.EngineStart)
		return nil, false, nil
	}
	if err := BringUp(ctx, d, door); err != nil {
		return nil, false, err
	}
	return door, false, nil
}

// upLine is the line that starts the fleet, which the Engine then owns.
func upLine() string { return names.Expand(names.Tool + " {up}") }
