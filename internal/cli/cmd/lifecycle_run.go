package cmd

// The Lifecycle's two acts, through what stop and start do: a stand-down
// is stop's, and a start is start's, inside the start checks, on the
// recorded session when asked to resume. remove and team call them, and
// each act goes to the Engine's worker for the fleet where it has one.

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
)

// The Commands the worker takes for the two acts.
const (
	lifeStandDown = "stand-down"
	lifeStart     = "start-again"
	// argAgent is the Command's argument naming whom it acts on.
	argAgent = "agent"
)

// StandDown asks t's session to stand down, waits for it to settle, and
// closes it when it is clean and pushed. A refusal is the error, with what
// stop printed on stderr saying what is unsaved.
func (machineLife) StandDown(ctx context.Context, t Target) error {
	fl, code := openFleetQuiet(t.Dirs, t.Formation.Path())
	if fl == nil {
		return fmt.Errorf("the roster %s could not be read (exit %d)", t.Formation.Path(), code)
	}
	// The hold is the caller's, written before the hand-off.
	if t.Hold && act.Load() == nil {
		if code := holdStopped(ctx, fl, []string{t.Agent.Name}, names.Remove); code != 0 {
			return fmt.Errorf("could not hold %s down from the watch (exit %d)", t.Agent.Name, code)
		}
	}
	args := map[string]string{argAgent: t.Agent.Name, "hold": strconv.FormatBool(t.Hold)}
	return handLife(ctx, fl, lifeStandDown, args, func() error { return standDown(ctx, fl, t) })
}

// standDown is StandDown's act, here.
func standDown(ctx context.Context, fl *crew, t Target) error {
	fl.read(ctx)
	if fl.World.Unread != "" {
		return fmt.Errorf("what runs could not be read: %s", fl.World.Unread)
	}
	for _, a := range fl.Agents {
		if a.Name == t.Agent.Name {
			if code := stopAgent(ctx, fl, a, StopOptions{File: t.Formation.Path(), Name: a.Name}, t.Hold); code != 0 {
				return fmt.Errorf("skein stop %s refused (exit %d)", a.Name, code)
			}
			return nil
		}
	}
	return fmt.Errorf("%s is not in the roster", t.Agent.Name)
}

// Start starts t through the project's launcher, inside the start checks: on its
// recorded session when resume is true and it has one, fresh otherwise.
func (machineLife) Start(ctx context.Context, t Target, resume bool) error {
	fl, code := openFleetQuiet(t.Dirs, t.Formation.Path())
	if fl == nil {
		return fmt.Errorf("the roster %s could not be read (exit %d)", t.Formation.Path(), code)
	}
	defer fl.round(ctx).Release() //nolint:errcheck // the lock goes with the process anyway
	args := map[string]string{argAgent: t.Agent.Name, "resume": strconv.FormatBool(resume)}
	return handLife(ctx, fl, lifeStart, args, func() error { return startAgain(ctx, fl, t, resume) })
}

// startAgain is Start's act, here, under the round lock.
func startAgain(ctx context.Context, fl *crew, t Target, resume bool) error {
	fl.read(ctx)
	only(fl, t.Agent.Name)
	for i := range fl.Agents {
		if fl.Agents[i].Name == t.Agent.Name {
			fl.Agents[i].Restarting = true
			// A change that takes a fresh session asks for one; one that keeps
			// the conversation leaves it to the rule.
			fl.Agents[i].Fresh = !resume
		}
	}
	p := plan.Make(ctx, fl.World, fl.guards(), fl.Now())
	if p.Unread != "" {
		return fmt.Errorf("nothing can be planned: %s", p.Unread)
	}
	// its home and account, as every start's: the trust and acceptance its
	// home needs are given, and said, as start's are
	place(ctx, fl, &p)
	a, ok := actionFor(p, t.Agent.Name)
	switch {
	case !ok:
		return fmt.Errorf("%s is not in the roster", t.Agent.Name)
	case a.Do == plan.Leave:
		return fmt.Errorf("%s is %s", t.Agent.Name, a.Reason)
	case heldBack(a):
		return fmt.Errorf("%s was not started: %s", t.Agent.Name, a.Reason)
	case !a.Starts():
		return fmt.Errorf("%s is queued %s: %s", t.Agent.Name, ordinal(a.Position), a.Reason)
	}
	keep := plan.Plan{Schema: p.Schema, Project: p.Project, Actions: []plan.Action{a}}
	for _, w := range fl.homeWrites(ctx, keep) {
		con.Info("%s", con.Attn("warning: "+w))
	}
	if err := pluginFor(fl, keep); err != nil {
		return err
	}
	res := plan.Apply(ctx, keep, fl.Agents, fl.World.Observed, fl.deps(nil)) //nolint:contextcheck // a start's wake line is written by ledger.Append, which takes no context
	if len(res) == 1 && res[0].Err != "" {
		return fmt.Errorf("%s did not start: %s", t.Agent.Name, res[0].Err)
	}
	return nil
}

// handLife does do, command's act with args, through the Engine's worker, or
// here where the Engine took nothing.
func handLife(ctx context.Context, fl *crew, command string, args map[string]string, do func() error) error {
	var err error
	agent := args[argAgent]
	steps := plan.Plan{Project: fl.Roster.Project, Actions: []plan.Action{{Agent: agent, Do: command}}}
	code := handOrApply(ctx, fl, command, args, steps, func() int {
		if err = do(); err != nil {
			told(enginecmd.Refused(agent, err.Error()))
			return ending.Code(ending.Refused)
		}
		return 0
	})
	if err == nil && code != 0 {
		err = fmt.Errorf("the Engine's worker did not finish the %s of %s (exit %d)", command, agent, code)
	}
	return err
}

// lifeRun is one of the two acts in the worker, from its Command's args
// against the roster at file.
func lifeRun(command, file string, args map[string]string) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	fl, code := openFleetQuiet(d, file)
	if fl == nil {
		return code
	}
	a, ok := fl.Roster.Agent(args[argAgent])
	if !ok {
		told(enginecmd.Refused(args[argAgent], "it is not in the roster"))
		return ending.Code(ending.Usage)
	}
	t := target(d, fl.Roster, a)
	t.Hold, _ = strconv.ParseBool(args["hold"]) //nolint:errcheck // absent is false
	var err error
	ctx := context.Background() //nolint:forbidigo // a Command's run is handed no context, as Up's is not
	if command == lifeStandDown {
		err = Life.StandDown(ctx, t)
	} else {
		resume, _ := strconv.ParseBool(args["resume"]) //nolint:errcheck // absent is false
		err = Life.Start(ctx, t, resume)
	}
	if err != nil {
		return ending.Code(ending.Refused)
	}
	return 0
}

// openFleetQuiet is openFleet whose failure lines go nowhere: the caller
// returns them as its error.
func openFleetQuiet(d paths.Dirs, file string) (*crew, int) {
	was := os.Stderr
	devnull, err := os.Open(os.DevNull)
	if err == nil {
		os.Stderr = devnull
		defer func() { os.Stderr = was; _ = devnull.Close() }()
	}
	return openFleet(d, file)
}
