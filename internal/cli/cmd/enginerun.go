package cmd

// run's apply through the Engine: each try of run's wait hands its plan,
// one instance's start under the name the command chose, to the fleet's
// worker, which runs that one try as the caller and answers. A refusal
// keeps the command's wait going; the command alone writes the refusal
// or the expiry it ends on.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// errNotAnswered is a Command the Engine took and has not said is done.
var errNotAnswered = errors.New("the Engine took this and has not said it is done")

// runName is the name of kind's new instance: the one the Command names,
// in the worker, so its plan is the caller's; a new one otherwise.
func runName(kind string) string {
	if a := act.Load(); a != nil && a.args["name"] != "" {
		return a.args["name"]
	}
	return kind + "-" + hex4()
}

// handRun is one try of run's, its plan one shown: handed, with what the
// Engine's worker did, or not, and then the plugin the command's own
// apply needs is in place, or err says why not.
func handRun(ctx context.Context, fl *crew, o RunOptions, name string, one plan.Plan) (bool, string, bool, error) {
	if a := act.Load(); a != nil {
		if one.Digest() != a.digest {
			a.moved = true
			return false, "the fleet moved since this plan, so nothing was applied", true, nil
		}
		return false, "", false, ensurePlugin(fl.Dirs)
	}
	door := commandDoor(fl)
	if door == nil {
		return false, "", false, ensurePlugin(fl.Dirs)
	}
	c := spec.EngineCommand{Command: names.Run, Caller: agentEnv(), Args: map[string]string{
		"kind": o.Kind, "task": o.Task, "name": name, argPastLimit: strconv.FormatBool(o.PastLimit), accountKey: o.Account,
		argConfig: fl.Dirs.Config, argRuntimeHome: runtimeHome(fl.Dirs.Home),
	}}
	c.Fleet, c.File, c.Plan = fl.Roster.Project, rosterPath(fl.Roster), one.Digest()
	done, handed, err := handUp(ctx, fl.Dirs, door, c, 1)
	switch handed {
	case enginecmd.NoWorker:
		if errors.Is(err, spec.ErrEngineDown) {
			return false, "", true, err
		}
		con.Info("%s", con.Note("the Engine runs no worker for "+fl.Roster.Project+", so this command applies its own round"))
		return false, "", false, ensurePlugin(fl.Dirs)
	case enginecmd.NotAnswered:
		return false, "", true, errors.Join(errNotAnswered, err)
	case enginecmd.Done:
	}
	if done.Declined != "" {
		fl.round(ctx)
		con.Info("%s", con.Note("the Engine's worker took nothing: "+done.Declined+", so this command applies its own round"))
		return false, "", false, ensurePlugin(fl.Dirs)
	}
	return handedTry(done)
}

// handedTry is the worker's answer as one try of run's: started, held
// with its reason, which the wait goes on past, or failed.
func handedTry(a spec.EngineApplied) (bool, string, bool, error) {
	reason := ""
	for _, x := range a.Actions {
		if x.Outcome == spec.EngineActionDone {
			con.Info("%s", con.Note(x.Action))
			continue
		}
		reason = x.Reason
	}
	switch {
	case a.Code == 0:
		return true, "started", true, nil
	case len(a.Replan) > 0:
		return false, a.Replan[0], true, nil
	case ending.KindOf(a.Code) == ending.Failed:
		return false, "", true, fmt.Errorf("the Engine's worker: %s", reason)
	}
	return false, reason, true, nil
}

// notStarted is run's end where a try failed: not ready where the Engine
// took it and said nothing, or is down and could not be started, failed
// otherwise.
func notStarted(name string, err error) int {
	if errors.Is(err, spec.ErrEngineDown) {
		return ending.As(ending.NotReady, ui.End(ui.Refused(name+" was not started: "+err.Error())))
	}
	if errors.Is(err, errNotAnswered) {
		return ending.As(ending.NotReady, ui.End(ui.Refused(name+": the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows what runs")))
	}
	return ending.As(ending.Failed, ui.Die("%s did not start: %v", name, err))
}

// toldOrWritten is write, but in the worker it keeps the line as what the
// Command did, unwritten: the command that waits writes how it ended.
func toldOrWritten[D, L any](write func(D, L) error) func(D, L) error {
	return func(d D, l L) error {
		if a := act.Load(); a != nil {
			a.mu.Lock()
			a.told = append(a.told, l)
			a.mu.Unlock()
			return nil
		}
		return write(d, l)
	}
}

// keptRound is l, the command's round lock, kept where a hand-off lets it
// go once the Engine takes the Command.
func keptRound(l *plan.WatchLock) *plan.WatchLock {
	if !serving.Load() {
		commandRound = l
	}
	return l
}

// releaseRound lets l go, and the round lock taken again in its place
// where the Engine's worker declined.
func releaseRound(l *plan.WatchLock) error {
	letRoundGo()
	return l.Release()
}

// serving is whether this process is a worker that takes Commands, whose
// rounds and Commands take the round lock each for itself: it hands
// nothing on, so it keeps no lock to let go.
var serving atomic.Bool //nolint:gochecknoglobals // the process's, set once

// serve is cmds, this process now a worker that takes them.
func serve(cmds spec.EngineCommands) spec.EngineCommands {
	serving.Store(true)
	return cmds
}

// letRoundGo lets the command's round lock go, once the Engine took its
// Command.
func letRoundGo() {
	if commandRound != nil && !serving.Load() {
		_ = commandRound.Release() //nolint:errcheck // the lock goes with the process anyway
	}
}

// startFromArgs is start's options from a Command's args.
func startFromArgs(_ context.Context, file string, args map[string]string) int {
	fresh, _ := strconv.ParseBool(args["fresh"])                                                                                                   //nolint:errcheck // absent is false
	past, _ := strconv.ParseBool(args[argPastLimit])                                                                                               //nolint:errcheck // absent is false
	return Start(StartOptions{File: file, Name: args[argAgent], Branch: args["branch"], Fresh: fresh, PastLimit: past, Account: args[accountKey]}) //nolint:contextcheck // start takes no context: it makes its own, as its command does
}

// runFromArgs is run's options from a Command's args: one try, no wait.
func runFromArgs(_ context.Context, file string, args map[string]string) int {
	past, _ := strconv.ParseBool(args[argPastLimit])                                                                       //nolint:errcheck // absent is false
	return Run(RunOptions{File: file, Kind: args["kind"], Task: args["task"], PastLimit: past, Account: args[accountKey]}) //nolint:contextcheck // run takes no context: it makes its own, as its command does
}
