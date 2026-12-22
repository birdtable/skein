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
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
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
	done, handed, err := handUp(ctx, fl, door, c, 1)
	switch handed {
	case enginecmd.Untaken, enginecmd.NoWorker:
		return false, "", true, err
	case enginecmd.NotAnswered:
		return false, "", true, errors.Join(errNotAnswered, err)
	case enginecmd.Done:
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
		return ending.As(ending.NotReady, ui.End(ui.Refused(name+" was not started: "+err.Error()).Because(engineCause(err))))
	}
	if errors.Is(err, enginecmd.ErrUntaken) {
		return ending.As(ending.NotReady, ui.End(ui.Refused(name+": "+err.Error()).Because(engineCause(err))))
	}
	if errors.Is(err, errNotAnswered) {
		return ending.As(ending.NotReady, ui.End(ui.Refused(name+": the Engine took this and has not said it is done: "+names.Expand(names.Tool+" {status}")+" shows what runs").Because(sentCause(err))))
	}
	return because(reasons.CauseStartFailed, ending.As(ending.Failed, ui.Die("%s did not start: %v", name, err)))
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

// serving is whether this process is a worker that takes Commands, whose
// rounds and Commands take the fleet's turn each for itself.
var serving atomic.Bool //nolint:gochecknoglobals // the process's, set once

// serve is cmds, this process now a worker that takes them.
func serve(cmds spec.EngineCommands) spec.EngineCommands {
	serving.Store(true)
	return cmds
}

// fleetTurn is project's turn in the Engine's worker (loop.Turn), held
// while a round, or a Command the worker applies, plans and applies: one
// at a time, so neither starts or closes what the other just did. A
// command in a person's shell takes none: it plans, and the worker applies
// that plan only where the fleet has not moved since. A turn ctx ends
// waiting for is not held, and the apply goes on alone.
func fleetTurn(ctx context.Context, project string) func() {
	if !serving.Load() && act.Load() == nil {
		return func() {}
	}
	release, _ := loop.Turn(ctx, project)
	return release
}

// heldTurn is the fleet's turn as a command holds it (fleetTurn), which the
// command's starts let go while their folders are made and they launch, and
// take again to write what they did (plan.Deps.Outside): a round waits on
// no git and no launcher of a start the worker serves.
type heldTurn struct {
	project string
	mu      sync.Mutex
	release func()
}

// holding is project's turn, held through release.
func holding(project string, release func()) *heldTurn {
	return &heldTurn{project: project, release: release}
}

// let lets the turn go, the one last taken, once.
func (t *heldTurn) let() {
	t.mu.Lock()
	release := t.release
	t.release = func() {}
	t.mu.Unlock()
	release()
}

// outside runs slow with the turn let go, and waits for it again before it
// returns: one ctx ends waiting for is not held, and what follows goes on
// alone, as fleetTurn's does.
func (t *heldTurn) outside(ctx context.Context, slow func(context.Context)) {
	t.let()
	defer func() {
		release := fleetTurn(ctx, t.project)
		t.mu.Lock()
		t.release = release
		t.mu.Unlock()
	}()
	slow(ctx)
}

// turnWithin is the fleet's turn if it frees within d (fleetTurn), else
// false with nothing to release.
func turnWithin(ctx context.Context, project string, d time.Duration) (func(), bool) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	if !serving.Load() && act.Load() == nil {
		return func() {}, true
	}
	return loop.Turn(ctx, project)
}

// startFromArgs is start's options from a Command's args.
func startFromArgs(_ context.Context, file string, args map[string]string) int {
	fresh, _ := strconv.ParseBool(args["fresh"])                                                                                                   //nolint:errcheck // absent is false
	past, _ := strconv.ParseBool(args[argPastLimit])                                                                                               //nolint:errcheck // absent is false
	return Start(StartOptions{File: file, Name: args[argAgent], Branch: args["branch"], Fresh: fresh, PastLimit: past, Account: args[accountKey]}) //nolint:contextcheck // start takes no context: it makes its own, as its command does
}

// runFromArgs is run's options from a Command's args: one try, no wait.
func runFromArgs(ctx context.Context, file string, args map[string]string) int {
	past, _ := strconv.ParseBool(args[argPastLimit]) //nolint:errcheck // absent is false
	return Run(ctx, RunOptions{File: file, Kind: args["kind"], Task: args["task"], PastLimit: past, Account: args[accountKey]})
}
