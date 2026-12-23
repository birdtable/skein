package cmd

// stop NAME's applies through the Engine, as two Commands. The first, ask,
// is the fleet's worker holding the agent down and asking it to stand
// down (or closing a pane whose process ended), as the caller; the
// command then waits, reading only, with stop's own bound and words.
// Once the agent settled, the second, close, is the worker's R3 check
// read again and the close, of the session the ask named and no other.
// The command never closes a session itself once the Engine took either.

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The steps of a stop the worker applies, and what its ask found.
const (
	stepAsk, stepClose        = "ask", "close"
	askedIt, askGone, askPane = "asked", "gone", "pane"
)

// r3Before and r3After stand around why a close was refused over unsaved work,
// in the worker's reason, which its caller reads it back from (refusedFrom).
const r3Before, r3After = "left running: ", " (R3)"

// stopPlan is step of name's stop, as its digest reads it.
func stopPlan(project, name, step string) plan.Plan {
	return plan.Plan{Project: project, Actions: []plan.Action{{Agent: name, Do: names.VerbStop + " " + step}}}
}

// tell keeps an action the worker's command said as what its Command did.
func tell(ctx context.Context, outcome, action, reason string) {
	if a := commandOf(ctx); a != nil {
		a.mu.Lock()
		a.told = append(a.told, spec.EngineAction{Action: action, Outcome: outcome, Reason: reason})
		a.mu.Unlock()
	}
}

// stopHanded is stop's end where the Engine's worker applied it, true; or
// the hold of a, where held, as stop takes it before its own stand-down,
// false, where the Engine is down and the command stands a down itself,
// starting no Engine (ownStop).
func stopHanded(ctx context.Context, fl *crew, a plan.Agent, o StopOptions) (int, bool) {
	held := !a.Instance
	door := commandDoor(ctx, fl)
	if con.DryRun() || door == nil || commandOf(ctx) != nil {
		return holdOwn(ctx, fl, a.Name, held), false
	}
	done, handed, err := handStop(ctx, fl, door, a.Name, map[string]string{argStep: stepAsk})
	switch handed {
	case enginecmd.Untaken:
		return tookNone(err), true
	case enginecmd.NoWorker:
		con.Info("%s", con.Note(ownStop(a.Name)))
		return holdOwn(ctx, fl, a.Name, held), false
	case enginecmd.NotAnswered:
		return stopNotAnswered(a.Name, err), true
	case enginecmd.Done:
	}
	last := lastAction(done)
	if done.Code != 0 || !strings.HasPrefix(last.Reason, askedIt+"\n") {
		heldSay(fl, a.Name, held, done.Code == 0)
		return stopSaid(a.Name, done), true
	}
	return waitThenClose(ctx, fl, a, o, held, last.Reason), true
}

// holdOwn is stop's own hold of name, where held: a stop the command
// applies itself, as it always has.
func holdOwn(ctx context.Context, fl *crew, name string, held bool) int {
	if !held {
		return 0
	}
	return holdStopped(ctx, fl, []string{name}, names.VerbStop)
}

// handStop hands step of name's stop, with args, to the worker.
func handStop(ctx context.Context, fl *crew, door spec.EngineDoor, name string, args map[string]string) (spec.EngineApplied, enginecmd.Handed, error) {
	args["agent"], args[argConfig], args[argRuntimeHome] = name, fl.Dirs.Config, runtimeHome(ctx, fl.Dirs.Home)
	c := spec.EngineCommand{Command: names.VerbStop, Caller: agentEnv(), Fleet: fl.Roster.Project, File: rosterPath(fl.Roster), Args: args,
		Plan: stopPlan(fl.Roster.Project, name, args[argStep]).Digest()}
	return hand(ctx, door, fl, c, 1)
}

// ownStop is the note of a stop of who the command applies itself, where
// the Engine does not answer. A stop never starts the Engine: with it
// down, the command asks for R3's stand-down itself, as before the Engine,
// and its lines go unrecorded, which the ledger says once.
func ownStop(who string) string {
	return "the Engine does not answer, so this command stands " + who + " down itself and starts no Engine"
}

// stopNotAnswered is stop's end where the Engine took a step and did not
// say it is done: not ready, with the line that stops it again.
func stopNotAnswered(name string, err error) int {
	if err != nil {
		ui.Warn("the Engine: %v", err)
	}
	ui.End(ui.StoppedAt("the Engine took this and has not said it is done; nothing more is asked of "+name+" here", stopLine(name)).Because(sentCause(err)))
	return ending.Code(ending.NotReady)
}

// stopSaid is name's stop's end in the worker's words.
func stopSaid(name string, a spec.EngineApplied) int {
	last := lastAction(a)
	if a.Code == 0 {
		return ui.End(ui.Done(last.Action))
	}
	if out, ok := refusedFrom(last); ok {
		return endUnsaved(name, out)
	}
	return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(last.Action)))
}

// heldSay is stop's note of the hold on name, where held, once its outcome
// is known: down, or running on.
func heldSay(fl *crew, name string, held, down bool) {
	if held {
		heldNote([]string{name}, down, plan.NotesLeft(fl.Dirs, fl.Roster.Project, []string{name}))
	}
}

// askedWords is the request s's ask wrote, as the worker answers it.
func askedWords(s stopping) string {
	return strings.Join([]string{askedIt, s.Request.Session, s.Request.Nonce, s.Request.By}, "\n")
}

// askedFrom is the stopping of a that the worker's ask, in words, asked.
func askedFrom(fl *crew, a plan.Agent, words string) stopping {
	f := append(strings.Split(words, "\n"), "", "", "", "")
	s := stopping{Name: a.Name, Dir: workDir(fl, a), Session: f[1], Handle: fl.World.Observed[a.Name].Handle, Made: a.Instance}
	s.Request.Session, s.Request.Nonce, s.Request.By = f[1], f[2], f[3]
	return s
}

// waitThenClose is stop's wait for a, which the worker asked, and then
// the worker's close: today's bound and words, reading only here.
func waitThenClose(ctx context.Context, fl *crew, a plan.Agent, o StopOptions, held bool, words string) int {
	s := askedFrom(fl, a, words)
	con.Change("ask %s to stand down  session %s", s.Name, s.Session)
	wait := waitOr(o.Wait)
	asked := fleetNow()
	deadline, unheard := fl.by, asked.Add(min(deliverWait, wait)) // the command's wait, from its start (Stop)
	for {
		if why, ok := fl.Settled(ctx, a.Name, s.Request); ok {
			con.Info("%s", con.Note(why))
			break
		}
		if bound, over := pastBound(fl, s, deadline, unheard, wait); over {
			heldSay(fl, a.Name, held, false)
			ui.End(ui.StoppedAt(unsettled(ctx, fl, s, bound), stopLine(a.Name)+" checks again"))
			return ending.Code(ending.Refused)
		}
		<-fleetAfter(stopPoll)
		fl.read(ctx)
	}
	door := commandDoor(ctx, fl)
	if door == nil {
		return stopNotAnswered(a.Name, nil)
	}
	done, handed, err := handStop(ctx, fl, door, a.Name, map[string]string{argStep: stepClose, "asked": words})
	if handed != enginecmd.Done {
		heldSay(fl, a.Name, held, false)
		return stopNotAnswered(a.Name, err)
	}
	heldSay(fl, a.Name, held, done.Code == 0)
	return stopSaid(a.Name, done)
}

// stopFromArgs is the worker's step of a stop, from a Command's args.
func stopFromArgs(ctx context.Context, file string, args map[string]string) int {
	fl, code := startFleet(ctx, file)
	if fl == nil {
		return code
	}
	if fl.read(ctx); fl.World.Unread != "" {
		return ending.As(ending.Failed, ui.Die("what runs could not be read: %s", fl.World.Unread))
	}
	if args[argAgents] != "" {
		return askTeam(ctx, fl, args)
	}
	a := plan.Named(fl.Agents, args["agent"])
	if a.Name == "" {
		return ending.As(ending.Usage, ui.Die("%s has no agent or running instance called %s", fl.Roster.Project, args["agent"]))
	}
	if code := mayAct(ctx, fl, names.VerbStop, a.Name); code != 0 {
		return code
	}
	if args[argStep] == stepClose {
		return closeAsked(ctx, fl, a, args["asked"])
	}
	if code := holdOwn(ctx, fl, a.Name, !a.Instance); code != 0 {
		return code
	}
	s, step, code := beginStop(ctx, fl, a)
	switch step {
	case stopGone:
		tell(ctx, spec.EngineActionDone, a.Name+" is not running", askGone)
		return 0
	case stopOutside:
		tell(ctx, spec.EngineActionRefused, outsideWhy(fl, a.Name), "")
		return ending.Code(ending.Refused)
	case stopPane:
		tell(ctx, spec.EngineActionDone, a.Name+"'s pane is closed", askPane)
		return 0
	case stopFailed:
		return code
	case stopAsk:
	}
	if code := askStop(ctx, fl, &s); code != 0 {
		return code
	}
	tell(ctx, spec.EngineActionDone, "asked "+a.Name+" to stand down", askedWords(s))
	return 0
}

// closeAsked is the worker's close of a, asked as words say: refused
// where a now runs another session than the one asked, or has not
// settled; R3's check read again, and the close where it is clean and
// pushed.
func closeAsked(ctx context.Context, fl *crew, a plan.Agent, words string) int {
	asked := askedFrom(fl, a, words)
	s, step, code := beginStop(ctx, fl, a)
	switch step {
	case stopGone, stopPane:
		clearAccountBy(ctx, fl.Dirs, fl.Roster.Project, a.Name)
		tell(ctx, spec.EngineActionDone, a.Name+" is closed: "+stopOutcome{}.Said(), "")
		return 0
	case stopOutside:
		tell(ctx, spec.EngineActionRefused, outsideWhy(fl, a.Name), outsideWhy(fl, a.Name))
		return ending.Code(ending.Refused)
	case stopFailed:
		return code
	case stopAsk:
	}
	if s.Session != asked.Session {
		why := fmt.Sprintf("now runs session %s, not %s, which was asked to stand down: nothing is closed", short8(s.Session), short8(asked.Session))
		tell(ctx, spec.EngineActionRefused, a.Name+" "+why, why)
		return ending.Code(ending.Refused)
	}
	s.Request = asked.Request
	if _, ok := fl.Settled(ctx, a.Name, s.Request); !ok {
		tell(ctx, spec.EngineActionRefused, a.Name+" has not settled since it was asked: nothing is closed", "has not settled since it was asked: nothing is closed")
		return ending.Code(ending.NotReady)
	}
	out := fl.CloseStopped(ctx, s)
	switch {
	case out.Closed:
		clearAccountBy(ctx, fl.Dirs, fl.Roster.Project, a.Name)
		said, stood := a.Name+" is closed: "+stopOutcome{}.Said(), ""
		if out.Stood {
			said, stood = a.Name+" stood down clean, pushed, and is closed", closeStood
		}
		tell(ctx, spec.EngineActionDone, said, stood)
		return 0
	case out.Code == ending.Code(ending.Refused):
		tell(ctx, spec.EngineActionRefused, fmt.Sprintf("%s is left running: %s (R3)", a.Name, out.Why), refusedReason(out))
	default:
		tell(ctx, spec.EngineActionFailed, out.Why, out.Why)
	}
	return out.Code
}
