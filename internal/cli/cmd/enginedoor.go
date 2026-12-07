package cmd

// skein-engine's socket from a person's command: up and start find the
// Engine up as they open the fleet, and start its unit through the service
// where it does not answer, saying so; a plain up --apply is one round of
// its own and hands the Engine nothing (only up --apply --watch hands the
// fleet over, onto the Engine's list), and stop --all has the Engine let
// the fleet go. Each is one request and fails
// open (R9): what could not be started or read is said, and the command
// runs its own round. A dry run sends nothing and starts nothing (R1). An
// agent's command, the Engine's own worker and the hook never start it.

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineDoor is the client of skein-engine's socket in a state folder, as
// cmd/skein wires it; nil asks no engine.
var EngineDoor func(state string) spec.EngineDoor //nolint:gochecknoglobals // the binary's wiring, as Service

// How long the socket is waited for after the service started the Engine.
const engineAnswerWait = 2 * time.Second

// upsFleet is up's fleet, opened as openFleetOn opens it. A person's up
// that plans a round, not a watch and not the plan's JSON, finds the
// Engine up (wakeEngine), and makes its one round itself.
func upsFleet(o PlanOptions) (*crew, int) {
	fl, code := openFleetOn(o.File, o.Account)
	if fl != nil && !o.Watch && !o.JSON {
		_, fl.unread = wakeEngine(context.Background(), fl.Dirs, fl.Roster.Project, ownRound) //nolint:forbidigo // the command has no context of its own, as Start's ctx on main
	}
	return fl, code
}

// startsFleet is start's fleet, opened as openFleetOn opens it. A person's
// start that is not the plan's JSON finds the Engine up (wakeEngine).
func startsFleet(o StartOptions) (*crew, int) {
	fl, code := openFleetOn(o.File, o.Account)
	if fl != nil && !o.JSON {
		_, fl.unread = wakeEngine(context.Background(), fl.Dirs, fl.Roster.Project, ownRound) //nolint:forbidigo // the command has no context of its own, as Start's ctx on main
	}
	return fl, code
}

// stopsFleet is stop --all's or --team's fleet, opened as startFleet opens
// it. A person's stop of the whole fleet, stop --all, has the Engine let it
// go first, as the stop's intent: the stand-downs that follow are the
// command's own.
func stopsFleet(o StopOptions) (*crew, int) {
	fl, code := startFleet(o.File)
	if fl != nil && o.Team == "" && len(o.Names) == 0 {
		letFleetGo(context.Background(), fl.Dirs, fl.Roster.Project) //nolint:forbidigo // the command has no context of its own, as Start's ctx on main
	}
	return fl, code
}

// personsDoor is the Engine's client for a person's command on project,
// nil for an agent's, the Engine's worker for it, or where none is wired.
func personsDoor(d paths.Dirs, project string) spec.EngineDoor {
	return doorFor(d, project, agentEnv())
}

// doorFor is personsDoor with agent, the command's SKEIN_AGENT, read.
func doorFor(d paths.Dirs, project, agent string) spec.EngineDoor {
	if EngineDoor == nil || d.State == "" || agent != "" || underService(project) {
		return nil
	}
	return EngineDoor(d.State)
}

// wakeEngine is the Engine's client once it answers: where it does not,
// the service starts its unit, said in one line, or what kept it from
// starting is said, with otherwise, what the command does without it. nil
// where the Engine does not answer; unread where it answered with something
// that could not be read, so nothing is to be handed to it.
func wakeEngine(ctx context.Context, d paths.Dirs, project, otherwise string) (_ spec.EngineDoor, unread bool) {
	door := personsDoor(d, project)
	if door == nil {
		return nil, false
	}
	err := door.Up(ctx)
	if err == nil {
		return door, false
	}
	if !errors.Is(err, spec.ErrEngineDown) {
		con.Info("%s", con.Attn("the Engine could not be read, so "+otherwise+": "+err.Error()))
		return nil, true
	}
	l := launchd()
	if l == nil {
		return nil, false
	}
	label := l.EngineLabel()
	job, err := l.State(ctx, label)
	switch {
	case err != nil:
		con.Info("%s", con.Attn("the Engine does not answer, and whether "+label+" is loaded could not be read ("+err.Error()+"), so "+otherwise))
		return nil, false
	case !job.Installed:
		con.Info("%s", con.Note("the Engine is not installed, so it was not started: "+upWatchLine()+" installs it"))
		return nil, false
	case job.Phase == spec.PhaseRunning:
		con.Info("%s", con.Note(label+" runs, and the Engine does not answer on its socket yet: "+otherwise))
		return nil, false
	}
	con.Change("start %s  the Engine, which does not answer on its socket, as %s does", label, names.Expand(names.Tool+" engine {start}"))
	if con.DryRun() {
		return nil, false
	}
	if err := l.Start(ctx, label); err != nil {
		con.Info("%s", con.Attn("the Engine could not be started ("+err.Error()+"), so "+otherwise))
		return nil, false
	}
	if door.Await(ctx, time.Now().Add(engineAnswerWait)) == nil {
		return door, false
	}
	con.Info("%s", con.Note("the Engine does not answer on its socket yet: "+otherwise))
	return nil, false
}

// letFleetGo has the Engine let project go, where it answers and owns it:
// one request, which a dry run does not send. An Engine that is down owns
// nothing, so it is not started for this.
func letFleetGo(ctx context.Context, d paths.Dirs, project string) {
	door := personsDoor(d, project)
	if door == nil || con.DryRun() {
		return
	}
	_, err := door.LetGo(ctx, project)
	switch {
	case err == nil:
		con.Info("%s", con.Note("the Engine let "+project+" go"))
	case errors.Is(err, spec.ErrEngineDown), errors.Is(err, spec.ErrEngineNotOwned):
	default:
		con.Info("%s", con.Attn("the Engine was not told to let "+project+" go: "+err.Error()))
	}
}

// upWatchLine is the line that installs the Engine and hands it the fleet.
func upWatchLine() string { return names.Expand(names.Tool + " {up} --apply --watch") }
