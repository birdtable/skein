package cmd

// skein-engine's socket from a person's command: up and start find the
// Engine up as they open the fleet, and start its unit where it does not
// answer, saying so; up --apply --watch hands the fleet over, and stop --all
// has the Engine let it go. Up and start refuse to apply what they could not
// start or read (R4). A dry run sends and starts nothing (R1); an agent's
// command, the Engine's own worker and the hook never start it.

import (
	"context"
	"errors"
	"slices"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineDoor is the client of skein-engine's socket in a state folder, as
// cmd/skein wires it; nil asks no engine.
var EngineDoor func(state string) spec.EngineDoor //nolint:gochecknoglobals // the binary's wiring, as Service

// upsFleet is up's fleet, opened as openFleetOn opens it. A person's up
// that plans a round, not a watch and not the plan's JSON, finds the
// Engine up (wakeEngine), and makes its one round itself.
func upsFleet(ctx context.Context, o PlanOptions) (*crew, int) {
	fl, code := openFleetOn(ctx, o.File, o.Account)
	if fl != nil && !o.Watch && !o.JSON {
		return woken(ctx, fl)
	}
	return fl, code
}

// startsFleet is start's fleet, opened as openFleetOn opens it. A person's
// start that is not the plan's JSON finds the Engine up (wakeEngine).
func startsFleet(ctx context.Context, o StartOptions) (*crew, int) {
	fl, code := openFleetOn(ctx, o.File, o.Account)
	if fl != nil && !o.JSON {
		return woken(ctx, fl)
	}
	return fl, code
}

// woken is fl once the Engine answers it (wakeEngine), and a refusal, not
// ready, where it is down and could not be started, or unread at an apply
// (R4): applied beside a worker mid round, it would start an agent twice.
func woken(ctx context.Context, fl *crew) (*crew, int) {
	door, unread, down := wakeEngine(ctx, fl.Dirs, fl.Roster.Project, ownRound)
	if unread && !con.DryRun() {
		down = errors.New("the Engine's answer could not be read, and an apply goes only through it")
	}
	if down != nil {
		return nil, ending.As(ending.NotReady, ui.End(ui.Refused("nothing was done: "+down.Error()).Because(engineCause(down))))
	}
	fl.Unread = unread
	// a dry run's Engine, down, is one its --apply starts
	fl.LedgerLater = door == nil && !unread && con.DryRun() && personsDoor(ctx, fl.Dirs, fl.Roster.Project) != nil
	return fl, 0
}

// stopsFleet is stop --all's or --team's fleet, opened as startFleet opens
// it. A person's stop of the whole fleet, stop --all, has the Engine let it
// go first, as the stop's intent: the stand-downs that follow are the
// command's own.
func stopsFleet(ctx context.Context, o StopOptions) (*crew, int) {
	fl, code := startFleet(ctx, o.File)
	if fl != nil && o.Team == "" && len(o.Names) == 0 {
		letFleetGo(ctx, fl.Dirs, fl.Roster.Project)
	}
	return fl, code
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
// not up, a refusal's words; an answer not read is said with otherwise,
// what the command does then, and is unread. nil where it does not answer.
func wakeEngine(ctx context.Context, d paths.Dirs, project, otherwise string) (_ spec.EngineDoor, unread bool, down error) {
	door := personsDoor(ctx, d, project)
	if door == nil {
		return nil, false, nil
	}
	err := door.Up(ctx)
	switch {
	case err == nil:
		return door, false, nil
	case !errors.Is(err, spec.ErrEngineDown):
		con.Info("%s", con.Attn("the Engine could not be read, so "+otherwise+": "+err.Error()))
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

// letFleetGo has the Engine let project go, where it answers and owns it:
// one request, which a dry run says and does not send. An Engine that is down owns
// nothing, so it is not started for this.
func letFleetGo(ctx context.Context, d paths.Dirs, project string) {
	door := personsDoor(ctx, d, project)
	if door == nil {
		return
	}
	if con.DryRun() {
		have, err := door.Fleets(ctx)
		switch {
		case errors.Is(err, spec.ErrEngineDown):
			con.Info("%s", con.Attn(engineNotTold(project)))
		case err == nil && slices.ContainsFunc(have.Fleets, func(f spec.EngineFleet) bool { return f.Name == project }):
			con.Change("take %s off the Engine  its rounds end, and the Engine runs on", project)
		}
		return
	}
	_, err := door.LetGo(ctx, project)
	switch {
	case err == nil:
		con.Info("%s", con.Note("the Engine let "+project+" go"))
	case errors.Is(err, spec.ErrEngineNotOwned):
	case errors.Is(err, spec.ErrEngineDown):
		con.Info("%s", con.Attn(engineNotTold(project)))
	default:
		con.Info("%s", con.Attn("the Engine was not told to let "+project+" go: "+err.Error()))
	}
}

// engineNotTold is said of an Engine that is down as a fleet stops: where it
// kept project it starts it again once it is up.
func engineNotTold(project string) string {
	return "the Engine is down, so it was not told to let " + project + " go: run this again once it is up"
}

// upWatchLine is the line that installs the Engine and hands it the fleet.
func upWatchLine() string { return names.Expand(names.Tool + " {up} --apply --watch") }
