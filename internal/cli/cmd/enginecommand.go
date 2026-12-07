package cmd

// An acting command's apply through the Engine. The command plans as it
// always has; where the Engine has a worker for its fleet, it hands the
// plan's digest to that worker and waits, never past the round's bound,
// for what was done. The worker runs the same command again, as the
// caller, under the round lock, and applies only where its plan is the
// one the caller was shown. Where nothing was taken, the command applies
// its own round, said in one line.

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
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
}

var (
	act          atomic.Pointer[acting]       //nolint:gochecknoglobals // one Command at a time, the worker's
	commandRound interface{ Release() error } //nolint:gochecknoglobals // the command's round lock, let go once the Engine takes its Command
)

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
			a.mu.Unlock()
		}
		return log(l)
	}
}

// told keeps line among what the worker's Command did, with nothing written.
func told(line any) { _ = tee(func(any) error { return nil })(line) } //nolint:errcheck // it writes nothing

// round takes the project's round lock for fl's command, kept where the
// hand-off can let it go.
func (fl *crew) round(ctx context.Context) interface{ Release() error } {
	return oneRound(ctx, fl.Dirs, fl.Roster.Project)
}

// handOrApply applies keep, command's plan with args, through the Engine's
// worker, or with apply where the Engine took nothing; in the worker it is
// apply, where keep is the plan its caller was shown.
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
		return ending.As(ending.NotReady, ui.End(ui.Refused("the fleet moved since this plan, so nothing was applied: run it again")))
	}
	door := commandDoor(fl)
	if door == nil || c.Args == nil {
		return apply()
	}
	c.Args[argConfig], c.Args[argRuntimeHome] = fl.Dirs.Config, runtimeHome(fl.Dirs.Home)
	c.Fleet, c.File, c.Plan = fl.Roster.Project, rosterPath(fl.Roster), keep.Digest()
	done, handed, err := hand(ctx, door, c, len(keep.Actions))
	switch handed {
	case enginecmd.NoWorker:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		con.Info("%s", con.Note("the Engine runs no worker for "+fl.Roster.Project+", so this command applies its own round"))
		return apply()
	case enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		return ending.As(ending.NotReady, ui.End(ui.Refused("the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows what runs")))
	case enginecmd.Done:
	}
	if done.Declined != "" {
		defer fl.round(ctx).Release() //nolint:errcheck // the lock goes with the process anyway
		con.Info("%s", con.Note("the Engine's worker took nothing: "+done.Declined+", so this command applies its own round"))
		return apply()
	}
	return applied(done)
}

// commandDoor is the Engine's socket for a Command of fl's: nil where the
// binary has none or the project runs under its own service.
func commandDoor(fl *crew) spec.EngineDoor {
	if EngineDoor == nil || fl.Dirs.State == "" || underService(fl.Roster.Project) {
		return nil
	}
	return EngineDoor(fl.Dirs.State)
}

// applied says what the worker did, each action on a line, and ends on
// the worker's code.
func applied(a spec.EngineApplied) int {
	last := ""
	for _, x := range a.Actions {
		line := x.Action
		if x.Reason != "" {
			line += ": " + x.Reason
		}
		if x.Outcome == spec.EngineActionDone {
			con.Info("%s", con.Note(line))
			continue
		}
		ui.Warn("%s", line)
		last = line
	}
	if a.Code == 0 {
		return ui.End(ui.Done("the Engine's worker applied it"))
	}
	if last == "" {
		last = fmt.Sprintf("the Engine's worker ended on %d", a.Code)
	}
	return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(last)))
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
	names.Run: runFromArgs, names.Park: parkFromArgs, names.Stop: stopFromArgs,
	lifeStandDown: func(ctx context.Context, file string, args map[string]string) int {
		return lifeRun(ctx, lifeStandDown, file, args)
	},
	lifeStart: func(ctx context.Context, file string, args map[string]string) int {
		return lifeRun(ctx, lifeStart, file, args)
	},
}

// startArgs is o's Command args; none for a start that prints JSON, whose
// shape the worker's answer would not keep, so it applies its own round.
func startArgs(o StartOptions) map[string]string {
	if o.JSON {
		return nil
	}
	return map[string]string{argAgent: o.Name, "branch": o.Branch, "fresh": strconv.FormatBool(o.Fresh), argPastLimit: strconv.FormatBool(o.PastLimit), accountKey: o.Account}
}

// upArgs is one up round's Command args; its --json is a dry run's, which
// hands nothing on.
func upArgs(o PlanOptions) map[string]string {
	return map[string]string{argPastLimit: strconv.FormatBool(o.PastLimit), accountKey: o.Account}
}

// withCommands starts the worker's Commands for fl beside its rounds, with the
// roster at file, and is ctx: nothing where the binary has no socket.
func withCommands(ctx context.Context, fl *crew, file string) context.Context {
	if EngineCommands == nil {
		return ctx
	}
	cmds := serve(EngineCommands(fl.Dirs.State))
	go enginecmd.Serve(ctx, cmds, fl.Roster.Project, func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
		if why := declined(c, fl.Dirs); why != "" {
			return spec.EngineApplied{Declined: why}
		}
		return doCommand(ctx, file, c)
	}, statusPoll, func(format string, a ...any) { ui.Warn(format, a...) })
	return ctx
}

// doCommand runs c in the worker as its caller, and is what it did.
func doCommand(ctx context.Context, file string, c spec.EngineCommand) spec.EngineApplied {
	run, ok := commandRuns[c.Command]
	if !ok {
		return spec.EngineApplied{Code: ending.Code(ending.Usage), Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: "the Engine's worker applies no " + c.Command}}}
	}
	a := &acting{agent: c.Caller, digest: c.Plan, args: c.Args}
	if c.Caller != "" {
		a.project = c.Fleet
	}
	act.Store(a)
	defer act.Store(nil)
	code := run(ctx, file, c.Args)
	out := enginecmd.Outcome(a.told, code)
	if a.moved {
		out.Replan = []string{"the fleet moved since this plan, so nothing was applied: run it again"}
	}
	if len(out.Actions) == 0 && code != 0 {
		out.Actions = []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: fmt.Sprintf("it ended %s", ending.KindOf(code))}}
	}
	return out
}
