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
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/environ"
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
	answered               bool // told is its answer's, and takes no more
	args                   map[string]string
	landed                 func([]spec.EngineAction) // told all it did so far, nil where nobody waits on it
}

// agentEnv is who runs this process's command: SKEIN_AGENT, which skein sets
// in every session it starts. A Command's caller is its context's (asker).
func agentEnv() string {
	return os.Getenv("SKEIN_AGENT") //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// callersFleet is the fleet this process's caller is an agent of, "" for a
// person: the fleet of the roster its launch named (SKEIN_ROSTER). SKEIN_FLEET
// alone does not say it, since a line that starts with SKEIN_FLEET=other acts
// on another fleet; it does in a session handed no roster.
func callersFleet(ctx context.Context) (string, error) {
	file := os.Getenv("SKEIN_ROSTER") //nolint:forbidigo // who runs the command, as agentEnv
	if agentEnv() == "" || file == "" {
		return fleetVar(), nil
	}
	d, err := foldersOr(ctx)
	if err != nil {
		return "", err
	}
	f, err := rostertree.LoadRoster(d, file)
	if err != nil {
		return "", fmt.Errorf("skein can't tell whose agent %s is, so nothing was done: %w", agentEnv(), err)
	}
	return f.Project, nil
}

// tee is the run log's writer log, each line it writes kept as what the
// worker's Command did, while one is applied.
func tee[L any](ctx context.Context, log func(L) error) func(L) error {
	return func(l L) error {
		if a := commandOf(ctx); a != nil {
			a.land(l)
		}
		return log(l)
	}
}

// teeLine is tee of a log that takes the context of what it records.
func teeLine[L any](ctx context.Context, log func(context.Context, L) error) func(context.Context, L) error {
	return func(at context.Context, l L) error {
		return tee(ctx, func(l L) error { return log(at, l) })(l)
	}
}

// told keeps line among what the worker's Command did, with nothing written.
func told(ctx context.Context, line any) { _ = tee(ctx, func(any) error { return nil })(line) } //nolint:errcheck // it writes nothing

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
	code, moved := handPlan(ctx, fl, c, keep, apply)
	if moved != nil {
		return endedAs(*moved)
	}
	return code
}

// handPlan is handAs, but for a plan the worker found the fleet moved from:
// moved is then the worker's answer, nothing of the plan applied and nothing
// said, for the caller to end on (endedAs) or to plan again.
func handPlan(ctx context.Context, fl *crew, c spec.EngineCommand, keep plan.Plan, apply func() int) (code int, moved *spec.EngineApplied) {
	if a := commandOf(ctx); a != nil {
		if keep.Digest() == a.digest {
			return apply(), nil
		}
		a.hasMoved()
		return ending.As(ending.NotReady, ui.End(ui.Refused("the fleet moved since this plan, so nothing was applied: run it again").Because(reasons.CauseFleetMoved))), nil
	}
	door := sayingLanded(commandDoor(ctx, fl), fl.starting)
	if door == nil {
		return apply(), nil
	}
	c.Args[argConfig], c.Args[argRuntimeHome] = fl.Dirs.Config, runtimeHome(ctx, fl.Dirs.Home)
	c.Fleet, c.File, c.Plan = fl.Roster.Project, rosterPath(fl.Roster), keep.Digest()
	done, handed, err := handUp(ctx, fl, door, c, len(keep.Actions))
	if handed != enginecmd.Done {
		return undone(handed, err, "the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows what runs"), nil
	}
	if len(done.Replan) > 0 {
		return 0, &done
	}
	return fl.starting.endedAs(done), nil // door told its actions as they landed
}

// tookNone is a command's end where an Engine answered and took nothing of
// it, as err says: nothing was done.
func tookNone(err error) int {
	return ending.As(ending.NotReady, ui.End(ui.Refused(err.Error()).Because(engineCause(err))))
}

// commandDoor is the Engine's socket for a Command of fl's: nil where the
// binary has none or the project runs under its own service.
func commandDoor(ctx context.Context, fl *crew) spec.EngineDoor {
	if EngineDoor == nil || fl.Unread || fl.Dirs.State == "" || underService(ctx, fl.Roster.Project) {
		return nil
	}
	return EngineDoor(fl.Dirs.State)
}

// commandRuns is each command the worker takes, run from its Command's
// args against the roster at file.
var commandRuns = map[string]func(ctx context.Context, file string, args map[string]string) int{ //nolint:gochecknoglobals // a table, read only
	names.VerbStart: startFromArgs,
	names.VerbRelease: func(ctx context.Context, file string, args map[string]string) int {
		return releaseIn(ctx, ReleaseOptions{File: file, Name: args[argAgent]})
	},
	names.VerbUp: func(ctx context.Context, file string, args map[string]string) int {
		past, _ := strconv.ParseBool(args[argPastLimit]) //nolint:errcheck // absent is false
		return upIn(ctx, PlanOptions{File: file, PastLimit: past, Account: args[accountKey], meant: strings.Fields(args[argMeant])})
	},
	names.VerbRun: runFromArgs, names.VerbPark: parkFromArgs, logNowCommand: logNowFromArgs, names.VerbStop: stopFromArgs, lifeLift: liftFromArgs,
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
	return map[string]string{argPastLimit: strconv.FormatBool(o.PastLimit), accountKey: o.Account, argMeant: strings.Join(o.meant, " ")}
}

// withCommands is the work of fl's worker, the roster at file: its Commands
// taken, each one's cost measured into cost as one served
// (engine.Rounds.Serve), and rounds beside them while the Engine keeps the
// fleet (enginecmd.Work). It is rounds alone where the binary has no socket,
// and in a worker a person runs by hand, whose line is their word for the
// rounds: the fleet's Commands are for the worker the Engine started. The
// writer of held NOW lines runs beside either: with the rounds, telling a
// lead of lines that stay unwritten, and while the fleet is not kept, for
// lines held before there was a worker, telling nobody (skein-engine tells
// their writers).
func withCommands(ctx context.Context, fl *crew, file string, cost *engine.Rounds, rounds func(context.Context) int) int {
	forge, runs, kept := logNowForge(), nowRuns(fl, "", ""), false
	runs.Stuck = runlogStuck(fl)
	writing := func(ctx context.Context) int {
		defer nowline.Writing(ctx, forge, runs, warned)()
		return rounds(ctx)
	}
	if EngineCommands == nil || !underService(ctx, fl.Roster.Project) {
		return writing(ctx)
	}
	cmds, do := EngineCommands(fl.Dirs.State), measured(cost, commandDo(fl, file))
	unkept := runs
	unkept.Stuck = nil
	stop := nowline.Writing(ctx, forge, unkept, warned)
	defer func() { stop() }()
	return enginecmd.Work(serving(ctx), func(asking context.Context, keeps func(bool)) {
		does := enginecmd.Does{Do: func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
			if kept {
				ctx = nowline.Holding(ctx, forge, runs)
			}
			return do(ctx, c)
		}, Keeps: func(now bool) {
			stop() // one writer at a time: the rounds bring their own
			stop, kept = func() {}, now
			keeps(now)
			if !now {
				stop = nowline.Writing(ctx, forge, unkept, warned)
			}
		}}
		enginecmd.Serve(asking, cmds, fl.Roster.Project, does, statusPoll, warned)
	}, writing)
}

// commandDo is how fl's worker does a Command, with the roster at file. One
// that carries its caller's environment, of a fleet the Engine does not own,
// runs in it and from the roster its caller planned from. The environment is
// the Command's context's, never the process's, which other fleets' work
// reads beside it.
func commandDo(fl *crew, file string) func(context.Context, spec.EngineCommand) spec.EngineApplied {
	return func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
		d := fl.Dirs
		if c.Env != nil {
			// the worker may have been started by another caller, whose
			// variables this one does not have
			e, err := environ.From(ctx)
			if err == nil {
				ctx, err = environ.Over(ctx, engine.Exact(c.Env, e.List(), carriedVars()...))
			}
			if err != nil {
				return spec.EngineApplied{Declined: "the Engine could not take the command's environment: " + err.Error()}
			}
			if ReadDirsIn != nil {
				e, _ = environ.From(ctx) //nolint:errcheck // the one Over carries
				if d, err = ReadDirsIn(e.Get); err != nil {
					return spec.EngineApplied{Declined: "the Engine could not read skein's folders in the command's environment: " + err.Error()}
				}
			}
		}
		if why := declined(ctx, c, d); why != "" {
			return spec.EngineApplied{Declined: why}
		}
		return doCommand(withFolders(ctx, d), cmp.Or(c.File, file), c)
	}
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
		return spec.EngineApplied{Code: ending.Code(ending.Usage), Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: "the Engine applies no " + c.Command}}}
	}
	a := &acting{agent: c.Caller, digest: c.Plan, args: c.Args, landed: enginecmd.Landed(ctx)}
	if c.Caller != "" {
		a.project = c.Fleet
	}
	// its lines go to the process's log beside every fleet's, so the first
	// and the last name whose they are
	whose := fmt.Sprintf("%s's %s, asked by %s", c.Fleet, c.Command, cmp.Or(c.Caller, roster.Operator))
	con.Info("%s", con.Note(whose+": begins"))
	code, cut := inHand(context.WithValue(ctx, actingKey{}, a), c, whose, func(ctx context.Context) int { return run(ctx, file, c.Args) })
	con.Info("%s", con.Note(whose+": ended "+cmp.Or(ending.KindOf(code), strconv.Itoa(code))))
	did, moved := a.answer()
	out := enginecmd.Outcome(did, code)
	if cut != nil {
		out.Actions = append(out.Actions, cut.said(c.Command, len(out.Actions) > 0))
		return out
	}
	if moved {
		out.Replan = []string{"the fleet moved since this plan, so nothing was applied: run it again"}
	}
	if len(out.Actions) == 0 && code != 0 {
		out.Actions = []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: fmt.Sprintf("it ended %s, and its reason is in the Engine's log alone: %s", ending.KindOf(code), names.Tool+" "+names.EngineLogs)}}
	}
	return out
}
