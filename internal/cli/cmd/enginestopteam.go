package cmd

// stop --all and stop --team through the Engine: one ask, the worker
// holding every agent down and asking each, then each settled agent's
// close handed as stop NAME's is, leaves first, with the fleet's own wait
// and summary in the command. Once the Engine leaves a close unanswered,
// nothing more is asked of it, and nothing is closed from the command.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// teamStop is a fleet's stop as the command says it: by, the command the
// hold names; again, the line that asks again; wait, the bound.
type teamStop struct {
	by, again string
	wait      time.Duration
}

const (
	// argAgents is a fleet stop's agents, by name, comma-joined, and
	// argStep the step of a stop.
	argAgents, argStep = "agents", "step"
	// closeStood is a close's reason where the agent stood down; a close's
	// other reasons are a refusal's words.
	closeStood = "stood"
)

// lastAction is the worker's last action, its words for how it ended; closing words
// (closed) are their sentence, a refusal's.
func lastAction(a spec.EngineApplied) spec.EngineAction {
	if len(a.Actions) == 0 {
		return spec.EngineAction{Action: fmt.Sprintf("the Engine's run of it ended on %d", a.Code)}
	}
	last := a.Actions[len(a.Actions)-1]
	if word, ok := strings.CutPrefix(last.Action, closingMark); ok {
		said := closingWords(word, last.Reason).What()
		return spec.EngineAction{Action: said, Outcome: spec.EngineActionRefused, Reason: said}
	}
	return last
}

// closeOwn is the command's own close of s, settled.
func (fl *crew) closeOwn(ctx context.Context, s stopping) stopOutcome {
	out := fl.CloseStopped(ctx, s)
	if out.Unsaved {
		con.Info("%s", con.Attn("unsaved: "+out.Why))
	}
	if out.Closed {
		clearAccountBy(ctx, fl.Dirs, fl.Roster.Project, s.Name)
	}
	return out
}

// teamHanded is the fleet's stop of agents, as t says it, where the
// Engine answered: its end, and true. false is a stop with the Engine
// down, which the command applies itself (ownStop).
func (fl *crew) teamHanded(ctx context.Context, agents []plan.Agent, t teamStop, tally *fleetTally) (int, bool) {
	door := commandDoor(ctx, fl)
	if con.DryRun() || door == nil || commandOf(ctx) != nil || len(agents) == 0 {
		return 0, false
	}
	all := strings.Join(plan.Names(agents), ",")
	done, handed, err := handStop(ctx, fl, door, all, map[string]string{argStep: stepAsk, argAgents: all, "by": t.by})
	switch {
	case handed == enginecmd.Untaken:
		return tookNone(err), true
	case handed == enginecmd.NoWorker:
		con.Info("%s", con.Note(ownStop("them")))
		return 0, false
	case handed == enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		ui.End(ui.StoppedAt("the Engine took this and has not said it is done; nothing more is asked here", t.again).Because(sentCause(err)))
		return ending.Code(ending.NotReady), true
	case done.Code != 0:
		return stopSaid("", done), true // an ask's, which names each agent
	}
	gone, pending := askedTeam(fl, agents, done, tally)
	tally.closeBy = fl.closeHanded(door)
	closeLeavesFirst(ctx, fl, agents, pending, t.wait, tally)
	return tally.end(gone, t.again, fl.Roster.Project), true
}

// askedTeam is the worker's ask of agents, done, in the tally: how many
// are not running, and the stand-downs asked.
func askedTeam(fl *crew, agents []plan.Agent, done spec.EngineApplied, tally *fleetTally) (int, map[string]stopping) {
	var gone []string
	pending := map[string]stopping{}
	for _, x := range done.Actions {
		name, rest, _ := strings.Cut(x.Reason, "\n")
		switch {
		case rest == askGone:
			gone = append(gone, name)
			tally.isDown(name)
		case rest == askPane:
			tally.panes++
			tally.isDown(name)
		case strings.HasPrefix(rest, askedIt+"\n"):
			pending[name] = askedFrom(fl, plan.Named(agents, name), rest)
		case x.Outcome == spec.EngineActionRefused:
			tally.refuse(name, x.Action)
		default:
			code, _ := strconv.Atoi(rest) //nolint:errcheck // the worker wrote it; 0 reads as failed below
			tally.fail(name, x.Action, max(code, ending.Code(ending.Failed)))
		}
	}
	if len(gone) > 0 {
		con.Info("%s", con.Note("not running: "+strings.Join(gone, ", ")))
	}
	return len(gone), pending
}

// closeHanded is the worker's close of a settled stand-down, through door,
// until the Engine leaves one unanswered: that one and every later one
// ends not ready, and none is closed here.
func (fl *crew) closeHanded(door spec.EngineDoor) func(context.Context, stopping) stopOutcome {
	lost := false
	return func(ctx context.Context, s stopping) stopOutcome {
		notReady := stopOutcome{Code: ending.Code(ending.NotReady), Why: "the Engine took its close and has not said it is done; nothing is closed here"}
		if lost {
			return notReady
		}
		done, handed, err := handStop(ctx, fl, door, s.Name, map[string]string{argStep: stepClose, "asked": askedWords(s)})
		if handed != enginecmd.Done {
			if err != nil {
				ui.Warn("the Engine: %v", err)
			}
			lost = true
			return notReady
		}
		last := lastAction(done)
		switch {
		case done.Code == 0:
			return stopOutcome{Closed: true, Stood: last.Reason == closeStood}
		case done.Code == ending.Code(ending.Refused):
			if out, ok := refusedFrom(last); ok {
				return out
			}
		}
		return stopOutcome{Code: done.Code, Why: last.Reason}
	}
}

// askTeam is the worker's ask of a fleet's stop: every agent held, by the
// command the caller named, and each asked, one action each, its reason
// the agent's name and what came of it.
func askTeam(ctx context.Context, fl *crew, args map[string]string) int {
	var agents []plan.Agent
	var hold []string
	for name := range strings.SplitSeq(args[argAgents], ",") {
		a := plan.Named(fl.Agents, name)
		if a.Name == "" {
			return ending.As(ending.Usage, ui.Die("%s has no agent or running instance called %s", fl.Roster.Project, name))
		}
		if agents = append(agents, a); !a.Instance {
			hold = append(hold, a.Name)
		}
	}
	if code := mayAct(ctx, fl, names.VerbStop, strings.Split(args[argAgents], ",")...); code != 0 {
		return code
	}
	if code := holdStopped(ctx, fl, hold, args["by"]); code != 0 {
		return code
	}
	for _, a := range agents {
		s, step, code := beginStop(ctx, fl, a)
		switch step {
		case stopGone:
			tell(ctx, spec.EngineActionDone, a.Name+" is not running", a.Name+"\n"+askGone)
		case stopPane:
			tell(ctx, spec.EngineActionDone, a.Name+"'s pane is closed", a.Name+"\n"+askPane)
		case stopOutside:
			tell(ctx, spec.EngineActionRefused, outsideWhy(fl, a.Name), a.Name)
		case stopFailed:
			tell(ctx, spec.EngineActionFailed, s.Failed, a.Name+"\n"+strconv.Itoa(code))
		case stopAsk:
			if code := askStop(ctx, fl, &s); code != 0 {
				tell(ctx, spec.EngineActionFailed, s.Failed, a.Name+"\n"+strconv.Itoa(code))
				continue
			}
			tell(ctx, spec.EngineActionDone, "asked "+a.Name+" to stand down", a.Name+"\n"+askedWords(s))
		}
	}
	return 0
}
