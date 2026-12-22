package cmd

// An acting command's apply through the Engine. The command plans as it
// always has; where the Engine has a worker for its fleet, it hands the
// plan's digest to that worker and waits, never past the round's bound,
// for what was done. The worker runs the same command again, as the
// caller, in the fleet's turn, and applies only where its plan is the
// one the caller was shown. Where an Engine answered and took nothing, the
// command refuses; with none, it starts one or refuses.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineCommands is the worker's side of the Engine's socket, set by the
// binary's wiring; nil where it is not wired, and then the worker takes
// no Command.
var EngineCommands func(state string) spec.EngineCommands //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// acting is the Command the Engine's worker is applying, while it does:
// its caller, whose words every check of who asks reads in place of the
// worker's own environment, the digest its plan must match, and what its
// apply wrote to the run log.
type acting struct {
	agent, project, digest string
	mu                     sync.Mutex
	told                   []any
	moved                  bool
	args                   map[string]string
	landed                 func([]spec.EngineAction) // told all it did so far, nil where nobody waits on it
}

var act atomic.Pointer[acting] //nolint:gochecknoglobals // one Command at a time, the worker's

// agentEnv is who runs the command: the Command's caller in the worker,
// and SKEIN_AGENT, which skein sets in every session it starts, otherwise.
func agentEnv() string {
	if a := act.Load(); a != nil {
		return a.agent
	}
	return os.Getenv("SKEIN_AGENT") //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// projectEnv is the project the caller is an agent of, as agentEnv.
func projectEnv() string {
	if a := act.Load(); a != nil {
		return a.project
	}
	return os.Getenv("SKEIN_PROJECT") //nolint:forbidigo // the caller's project: skein sets SKEIN_PROJECT in every session it starts
}

// tee is the run log's writer log, each line it writes kept as what the
// worker's Command did, while one is applied.
func tee[L any](log func(L) error) func(L) error {
	return func(l L) error {
		if a := act.Load(); a != nil {
			a.mu.Lock()
			a.told = append(a.told, l)
			if a.landed != nil {
				a.landed(enginecmd.Outcome(a.told, 0).Actions)
			}
			a.mu.Unlock()
		}
		return log(l)
	}
}

// told keeps line among what the worker's Command did, with nothing written.
func told(line any) { _ = tee(func(any) error { return nil })(line) } //nolint:errcheck // it writes nothing

// round takes the fleet's turn for fl's command (fleetTurn), and answers
// its release: the turn fl's starts step out of (fl.turn).
func (fl *crew) round(ctx context.Context) func() {
	fl.turn = holding(fl.Roster.Project, fleetTurn(ctx, fl.Roster.Project))
	return fl.turn.let
}

// handOrApply applies keep, command's plan with args, through the Engine's
// worker, or with apply where the binary has no Engine socket; in the worker it is apply,
// where keep is the plan its caller was shown.
func handOrApply(ctx context.Context, fl *crew, command string, args map[string]string, keep plan.Plan, apply func() int) int {
	return handAs(ctx, fl, spec.EngineCommand{Command: command, Args: args, Caller: agentEnv()}, keep, apply)
}

// handAs is handOrApply for c, its command, args and caller: the agent
// that runs the command, "" for a person.
func handAs(ctx context.Context, fl *crew, c spec.EngineCommand, keep plan.Plan, apply func() int) int {
	if a := act.Load(); a != nil {
		if keep.Digest() == a.digest {
			return apply()
		}
		a.moved = true
		return ending.As(ending.NotReady, ui.End(ui.Refused("the fleet moved since this plan, so nothing was applied: run it again").Because(reasons.CauseFleetMoved)))
	}
	door := sayingLanded(commandDoor(fl))
	if door == nil {
		return apply()
	}
	c.Args[argConfig], c.Args[argRuntimeHome] = fl.Dirs.Config, runtimeHome(fl.Dirs.Home)
	c.Fleet, c.File, c.Plan = fl.Roster.Project, rosterPath(fl.Roster), keep.Digest()
	done, handed, err := handUp(ctx, fl, door, c, len(keep.Actions))
	if handed != enginecmd.Done {
		return undone(handed, err, "the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows what runs")
	}
	return endedAs(done) // door told its actions as they landed
}

// tookNone is a command's end where an Engine answered and took nothing of
// it, as err says: nothing was done.
func tookNone(err error) int {
	return ending.As(ending.NotReady, ui.End(ui.Refused(err.Error()).Because(engineCause(err))))
}

// commandDoor is the Engine's socket for a Command of fl's: nil where the
// binary has none or the project runs under its own service.
func commandDoor(fl *crew) spec.EngineDoor {
	if EngineDoor == nil || fl.Unread || fl.Dirs.State == "" || underService(fl.Roster.Project) {
		return nil
	}
	return EngineDoor(fl.Dirs.State)
}

// commandRuns is each command the worker takes, run from its Command's
// args against the roster at file.
var commandRuns = map[string]func(ctx context.Context, file string, args map[string]string) int{ //nolint:gochecknoglobals // a table, read only
	names.Start: startFromArgs,
	names.Release: func(_ context.Context, file string, args map[string]string) int {
		return Release(ReleaseOptions{File: file, Name: args[argAgent]})
	},
	names.Up: func(_ context.Context, file string, args map[string]string) int {
		d, code := ReadFolders()
		if code != 0 {
			return code
		}
		past, _ := strconv.ParseBool(args[argPastLimit]) //nolint:errcheck // absent is false
		return Up(d, PlanOptions{File: file, PastLimit: past, Account: args[accountKey]})
	},
	names.Run: runFromArgs, names.Park: parkFromArgs, logNowCommand: logNowFromArgs, names.Stop: stopFromArgs, lifeLift: liftFromArgs,
	lifeStandDown: func(ctx context.Context, file string, args map[string]string) int {
		return lifeRun(ctx, lifeStandDown, file, args)
	},
	lifeStart: func(ctx context.Context, file string, args map[string]string) int {
		return lifeRun(ctx, lifeStart, file, args)
	},
}

// startArgs is o's Command args; its --json is a dry run's, which hands
// nothing on.
func startArgs(o StartOptions) map[string]string {
	return map[string]string{argAgent: o.Name, "branch": o.Branch, "fresh": strconv.FormatBool(o.Fresh), argPastLimit: strconv.FormatBool(o.PastLimit), accountKey: o.Account}
}

// upArgs is one up round's Command args; its --json is a dry run's, which
// hands nothing on.
func upArgs(o PlanOptions) map[string]string {
	return map[string]string{argPastLimit: strconv.FormatBool(o.PastLimit), accountKey: o.Account}
}

// withCommands is the work of fl's worker, the roster at file: its Commands
// taken, each one's cost measured into cost as one served
// (engine.Rounds.Serve), and rounds beside them while the Engine keeps the
// fleet (enginecmd.Work). It is rounds alone where the binary has no socket,
// and in a worker a person runs by hand, whose line is their word for the
// rounds: the fleet's Commands are for the worker the Engine started. The
// writer of held NOW lines runs with the rounds and no longer: it runs gh,
// which must not start while a Command has its caller's environment set.
func withCommands(ctx context.Context, fl *crew, file string, cost *engine.Rounds, rounds func(context.Context) int) int {
	forge, runs, kept := logNowForge(), nowRuns(fl, "", ""), false
	writing := func(ctx context.Context) int {
		defer nowline.Writing(ctx, forge, runs, warned)()
		return rounds(ctx)
	}
	if EngineCommands == nil || !underService(fl.Roster.Project) {
		return writing(ctx)
	}
	cmds, do := serve(EngineCommands(fl.Dirs.State)), measured(cost, commandDo(fl, file))
	return enginecmd.Work(ctx, func(asking context.Context, keeps func(bool)) {
		does := enginecmd.Does{Do: func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
			if kept {
				ctx = nowline.Holding(ctx, forge, runs)
			}
			return do(ctx, c)
		}, Keeps: func(now bool) { kept = now; keeps(now) }}
		enginecmd.Serve(asking, cmds, fl.Roster.Project, does, statusPoll, warned)
	}, writing)
}

// commandDo is how fl's worker does a Command, with the roster at file. One
// that carries its caller's environment, of a fleet the Engine does not own,
// runs in it and from the roster its caller planned from: no round runs
// beside it, so nothing else reads the environment meanwhile.
func commandDo(fl *crew, file string) func(context.Context, spec.EngineCommand) spec.EngineApplied {
	return func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
		d := fl.Dirs
		if c.Env != nil {
			// the worker may have been started by another caller, whose
			// variables this one does not have
			restore, err := inEnv(engine.Exact(c.Env, os.Environ(), carriedVars()...)) //nolint:forbidigo // read to unset what the caller has not
			defer restore()
			if err != nil {
				return spec.EngineApplied{Declined: "the worker could not take the command's environment: " + err.Error()}
			}
			if ReadDirs != nil {
				if d, err = ReadDirs(); err != nil {
					return spec.EngineApplied{Declined: "the worker could not read skein's folders in the command's environment: " + err.Error()}
				}
			}
		}
		if why := declined(c, d); why != "" {
			return spec.EngineApplied{Declined: why}
		}
		return doCommand(ctx, cmp.Or(c.File, file), c)
	}
}

// inEnv sets env in this process's environment, a variable named "" not
// set, and answers what puts back what was there.
func inEnv(env map[string]string) (restore func(), err error) {
	was := map[string]string{}
	restore = func() {
		for k := range env {
			if v, ok := was[k]; ok {
				_ = os.Setenv(k, v) //nolint:errcheck // a name and a value this process had
				continue
			}
			_ = os.Unsetenv(k) //nolint:errcheck // a name inEnv set
		}
	}
	for k, v := range env {
		if old, ok := os.LookupEnv(k); ok { //nolint:forbidigo // read to put it back
			was[k] = old
		}
		set := os.Setenv
		if v == "" {
			set = func(k, _ string) error { return os.Unsetenv(k) }
		}
		if e := set(k, v); e != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", k, e))
		}
	}
	return restore, err
}

// warned is ui.Warn, as the worker's Commands say what failed.
func warned(format string, a ...any) { ui.Warn(format, a...) }

// measured is do, each Command it does measured into cost as one served,
// named by its command.
func measured(cost *engine.Rounds, do func(context.Context, spec.EngineCommand) spec.EngineApplied) func(context.Context, spec.EngineCommand) spec.EngineApplied {
	return func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
		rd := cost.Serve(c.Command)
		defer rd.End()
		return do(ctx, c)
	}
}

// doCommand runs c in the worker as its caller, and is what it did.
func doCommand(ctx context.Context, file string, c spec.EngineCommand) spec.EngineApplied {
	run, ok := commandRuns[c.Command]
	if !ok {
		return spec.EngineApplied{Code: ending.Code(ending.Usage), Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: "the Engine's worker applies no " + c.Command}}}
	}
	a := &acting{agent: c.Caller, digest: c.Plan, args: c.Args, landed: enginecmd.Landed(ctx)}
	if c.Caller != "" {
		a.project = c.Fleet
	}
	defer bindActing(c.Command, a)()
	code := run(context.WithValue(ctx, actingKey{}, a), file, c.Args)
	out := enginecmd.Outcome(a.told, code)
	if a.moved {
		out.Replan = []string{"the fleet moved since this plan, so nothing was applied: run it again"}
	}
	if len(out.Actions) == 0 && code != 0 {
		out.Actions = []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: fmt.Sprintf("it ended %s", ending.KindOf(code))}}
	}
	return out
}
