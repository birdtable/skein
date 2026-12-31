package cmd

// skein engine stop and restart: a person's end of the Engine, as a machine
// Command the Engine applies to itself, so it exits cleanly and the service
// manager leaves it stopped, and then of skein-database. restart then starts
// the Engine as engine start does, which starts skein-database again. Each
// shows the fleets and agents it touches, and under --dry-run does nothing
// more (R1). An agent is refused.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// engineStopWait is how long an Engine told to stop is waited for: longer than
// it gives itself to end. A test shortens it.
var engineStopWait = spec.EngineStopWait //nolint:gochecknoglobals // a test shortens it

// What a down Engine does to an agent: its hook refuses an unanswered call.
const toolCallsRefused = "every agent's tool call is refused"

// EngineStopOptions is what engine stop does about agents that run: Park
// parks each first, WithAgents stands each down first, and Yes answers
// that stand-down's typed question. With neither, a running agent refuses
// the stop. BackTo is the release before this one that a person goes back to:
// the databases are set back to its layout once the Engine has ended, and with
// neither Park nor WithAgents the agents stay up, as over a restart.
type EngineStopOptions struct {
	Park, WithAgents, Yes bool
	BackTo                string
}

// EngineStop stops the running Engine, as o says, and then skein-database.
func EngineStop(ctx context.Context, d paths.Dirs, o EngineStopOptions) int {
	return engineStop(ctx, d, os.Getenv("SKEIN_AGENT"), false, o) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// EngineRestart stops the running Engine, then skein-database, and starts the
// Engine again, which starts skein-database.
func EngineRestart(ctx context.Context, d paths.Dirs) int {
	return engineStop(ctx, d, os.Getenv("SKEIN_AGENT"), true, EngineStopOptions{}) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// verbOf is what a stop does to the Engine, and has done, in words, and a
// restart where again.
func verbOf(again bool) (verb, past string) {
	if again {
		return "restart", "restarted"
	}
	return "stop", "stopped"
}

// engineStop is EngineStop, and EngineRestart where again, with who, the
// command's SKEIN_AGENT, read. A restart is refused before anything stops
// where the Engine's unit could not be read; with none installed it starts
// the program beside skein again (startEngine), once skein-database has ended
// too (betweenEngines). A stop is refused while
// an agent runs (standFirst), and one that parks first where an agent
// can't be parked (parkFirst), or one runs after the parks (openAfterParks).
// A restart touches no agent. An Engine of another door is ended all the
// same, spoken to in its own number (runningEngine). A stop with BackTo
// sets the databases back once no Engine runs (databasesBack).
func engineStop(ctx context.Context, d paths.Dirs, who string, again bool, o EngineStopOptions) int {
	verb, past := verbOf(again)
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not "+past+": "+who+" is an agent, and only a person runs the Engine")))
	}
	if EngineDoor == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't ask the Engine: it has no client of its socket, or no state folder"))
	}
	if code := canGoBack(o.BackTo); code != 0 {
		return code
	}
	door, owned, other, err := runningEngine(ctx, d.State)
	switch {
	case errors.Is(err, spec.ErrEngineDown) && again:
		return restartWithNone(ctx, d, who)
	case errors.Is(err, spec.ErrEngineDown):
		return engineAlreadyDown(ctx, d, o)
	case err != nil:
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("the Engine could not be read: %v", err)))
	}
	fleets := owned.Fleets
	var label, stay string
	var down bool
	var code int
	switch {
	case again:
		label, _, code = engineInstalled(ctx)
	case o.BackTo != "" && !o.Park && !o.WithAgents: // the agents stay up
	case other:
		code = putAwayOther(ctx, d, o, fleets)
	default:
		fleets, down, code = putAway(ctx, d, door, o, fleets)
		stay = stayPaused(ctx, d, o, owned.Fleets)
	}
	if code != 0 {
		return code
	}
	stopped := func(stay string) int {
		if o.BackTo != "" {
			return databasesBack(ctx, d, o.BackTo, stay)
		}
		return saysStopped(ctx, d.State, stay)
	}
	if down {
		return stopped(stay)
	}
	con.Change("%s the Engine", verb)
	if again {
		tidyItems(ctx, d)
	}
	sayStopPlan(ctx, d, again, fleets)
	sayDatabases(ctx, d, again, o.BackTo)
	if con.DryRun() {
		return dryRan("nothing " + past)
	}
	var mark restartMark
	var before ranBefore
	if again {
		before = ranIn(ctx, d, fleets)
		mark = marksRestart(d.State)
	}
	code, err = stopEngine(ctx, door, fleets, d.State)
	switch {
	case again && errors.Is(err, engine.ErrStillEnding):
		mark.notBack()
		return oldStillEnding(err)
	case err != nil:
		mark.notBack() // it may have taken the stop
		return ending.As(ending.Failed, ui.Die("%v", err))
	case code != 0:
		mark.notStopped()
		return code
	}
	if !again {
		clearsRestart(d.State) // one a failed restart left
		return stopped(stay + wasOther(d.State, other) + wentWrong(d.State))
	}
	ended := lastBuild(d.State)
	if code := betweenEngines(ctx, d); code != 0 {
		mark.notBack()
		return code
	}
	code = startEngine(ctx, d, EngineDoor(d.State), label, spec.Service.Restart, func() string {
		return releases(d.State, ended, other) + sayResumed(ctx, d, func(r fleetRuns) string { return r.resumed(before) })
	})
	if code != 0 {
		mark.notBack()
	}
	return code
}

// sayStopPlan is what a stop says before it acts, or a restart where again:
// how many agents run in each of fleets, what the stop does to them, and
// that skein-database is ended too.
func sayStopPlan(ctx context.Context, d paths.Dirs, again bool, fleets []spec.EngineFleet) {
	if !again || con.DryRun() { // a restart counts them once, as they are after it
		for _, f := range fleets {
			con.Info("%s", fleetRunsOf(ctx, d, f.Name, f.File, liveStatus).plan())
		}
	}
	if again {
		con.Info("%s", con.Note("the agents are untouched: they keep running, and a tool call waits up to 10 s for the Engine, then is refused"))
	} else {
		con.Info("%s", con.Note("until the Engine is up again, "+toolCallsRefused))
	}
	sayDatabaseStop(d.State)
}

// putAway does what o says about the machine's agents, and is the fleets the
// Engine owns once that is done: a fleet's last agent put down has it let the
// fleet go. They are read before what runs is, so a fleet owned after that is
// another plan, which the Engine refuses. down is an Engine that went down
// meanwhile, and a code not 0 a stop refused, said.
func putAway(ctx context.Context, d paths.Dirs, door spec.EngineDoor, o EngineStopOptions, owned []spec.EngineFleet) (now []spec.EngineFleet, down bool, code int) {
	if code := agentsFirst(ctx, d, o, owned); code != 0 {
		return nil, false, code
	}
	if con.DryRun() || !o.Park && !o.WithAgents {
		return owned, false, 0
	}
	f, err := door.Fleets(ctx)
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return nil, true, 0
	case err != nil:
		return nil, false, because(engineCause(err), ending.As(ending.Failed, ui.Die("the Engine was not stopped: it could not be read again: %v", err)))
	case o.Park:
		code = openAfterParks(ctx, d, f.Fleets)
	}
	return f.Fleets, false, code
}

// stayPaused is what a stop that paused the agents of fleets first adds to its
// last line: how many it paused, which the Engine's start leaves so and the
// fleet's start brings back, and how many were paused before, which only their
// own start does. It is "" for any other stop, and with none paused.
func stayPaused(ctx context.Context, d paths.Dirs, o EngineStopOptions, fleets []spec.EngineFleet) string {
	if !o.Park || con.DryRun() {
		return ""
	}
	n, before := 0, 0
	for _, f := range fleets {
		holds, err := holdsOf(d, f.Name).ReadStoppedIn(ctx)
		if err != nil {
			return "; any agent paused stays paused"
		}
		for _, h := range holds {
			switch {
			case h.For == plan.EngineStop:
				n++
			case h.Reason == plan.Parked:
				before++
			}
		}
	}
	var says string
	if n > 0 {
		says = "; " + plural(n, "agent is", "agents are") + " paused; " + names.Expand(names.Tool+" {up}") + " starts what this paused"
	}
	if before > 0 {
		says += "; before it, " + pausedStay(before)
	}
	return says
}

// saysStopped ends skein-database once the Engine is stopped, and the stop on
// what starts the Engine again, and on stay.
func saysStopped(ctx context.Context, state, stay string) int {
	until := names.Tool + " " + names.EngineStart
	if keptAtLogin(ctx) {
		until += " or your next login"
	}
	return endsWithDatabase(ctx, state, "the Engine is stopped until "+until+stay)
}

// wentWrong is what a stop adds to its last line where the Engine's end ran past
// its limit, what it ended without, and where it failed, on what. "" for any
// other end, and where how it ended can't be read.
func wentWrong(state string) string {
	if EngineTraces == nil {
		return ""
	}
	s, ran, err := EngineTraces(state).LastStop()
	if err != nil || !ran {
		return ""
	}
	says := ""
	if s.Cut != "" {
		says = fmt.Sprintf("; its end was cut, as it still waited for %s, and what was committed is read at its next start", s.Cut)
	}
	if s.Error != "" {
		says += "; it failed as it stopped: " + s.Error
	}
	return says
}

// oldStillEnding is a restart whose old Engine, as err says, has not ended,
// so nothing was started, and nothing starts the new one by itself: the
// commands that show when the old one has ended and start the new one.
func oldStillEnding(err error) int {
	return because(reasons.CauseEngineRestarting, ending.As(ending.NotReady, ui.Die(
		"%v. The new one is not started: %s engine shows once the old one has ended, and %s %s starts the new one then",
		err, names.Tool, names.Tool, names.EngineStart)))
}

// stopEngine stops the running Engine and says what it refused, its code; an
// Engine that could not be told, or has not ended, is the error, unsaid.
func stopEngine(ctx context.Context, door spec.EngineDoor, shown []spec.EngineFleet, state string) (int, error) {
	left := func() (spec.EngineStop, bool, error) { return spec.EngineStop{}, false, nil }
	if EngineTraces != nil {
		left = EngineTraces(state).LastStop
	}
	a, err := engine.Stop(ctx, door, shown, state, engineStopWait, engine.Workers{Left: left, Waiting: func(fleets []string, within time.Duration) {
		con.Info("%s", con.Note("waiting for "+engine.WorkersOf(fleets)+" to end, which the Engine gives up to "+within.String()))
	}})
	var refused []string
	for _, act := range a.Actions {
		if act.Outcome != spec.EngineActionDone {
			refused = append(refused, act.Reason)
		}
	}
	if err != nil {
		return 0, err
	}
	if a.Code != 0 {
		ui.End(ui.Refused("the Engine was not stopped: " + strings.Join(refused, "; ")))
	}
	return a.Code, nil
}
