package cmd

// stop --all and stop --team through the Engine: one ask, the worker
// holding every agent down and asking each, then each settled agent's
// close handed as stop NAME's is, leaves first, with the fleet's own wait
// and summary in the command. Once the Engine leaves a close unanswered,
// nothing more is asked of it, and nothing is closed from the command.

import (
	"context"
	"errors"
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

// lastAction is the worker's last action, its words for how it ended.
func lastAction(a spec.EngineApplied) spec.EngineAction {
	if len(a.Actions) == 0 {
		return spec.EngineAction{Action: fmt.Sprintf("the Engine's worker ended on %d", a.Code)}
	}
	return a.Actions[len(a.Actions)-1]
}

// closeOwn is the command's own close of s, settled.
func (fl *crew) closeOwn(ctx context.Context, s stopping) stopOutcome {
	out := fl.CloseStopped(ctx, s)
	if out.Closed {
		clearAccountBy(fl.Dirs, fl.Roster.Project, s.Name)
	}
	return out
}

// teamHanded is the fleet's stop of agents, as t says it, where the
// Engine's worker took it: its end, and true. false is a stop the Engine
// took nothing of, or one with the Engine down, which the command applies
// itself (ownStop).
func (fl *crew) teamHanded(ctx context.Context, agents []plan.Agent, t teamStop, tally *fleetTally) (int, bool) {
	door := commandDoor(fl)
	if con.DryRun() || door == nil || act.Load() != nil || len(agents) == 0 {
		return 0, false
	}
	all := make([]string, 0, len(agents))
	for _, a := range agents {
		all = append(all, a.Name)
	}
	done, handed, err := handStop(ctx, fl, door, strings.Join(all, ","), map[string]string{argStep: stepAsk, argAgents: strings.Join(all, ","), "by": t.by})
	switch {
	case handed == enginecmd.NoWorker || handed == enginecmd.Done && done.Declined != "":
		note := "the Engine's worker took nothing of it, so this command stops them itself"
		if errors.Is(err, spec.ErrEngineDown) {
			note = ownStop(err, fl.Roster.Project, "them")
		}
		con.Info("%s", con.Note(note))
		return 0, false
	case handed == enginecmd.NotAnswered:
		if err != nil {
			ui.Warn("the Engine: %v", err)
		}
		ui.End(ui.StoppedAt("the Engine took this and has not said it is done; nothing more is asked here", t.again))
		return ending.Code(ending.NotReady), true
	case done.Code != 0:
		return stopSaid(done), true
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
			gone, tally.down = append(gone, name), append(tally.down, name)
		case rest == askPane:
			tally.panes, tally.down = tally.panes+1, append(tally.down, name)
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
		if handed != enginecmd.Done || done.Declined != "" {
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
			return stopOutcome{Code: done.Code, Why: strings.TrimSuffix(strings.TrimPrefix(last.Reason, "left running: "), " (R3)")}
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
	if code := mayAct(fl, names.Stop, strings.Split(args[argAgents], ",")...); code != 0 {
		return code
	}
	if code := holdStopped(ctx, fl, hold, args["by"]); code != 0 {
		return code
	}
	for _, a := range agents {
		s, step, code := beginStop(ctx, fl, a)
		switch step {
		case stopGone:
			tell(spec.EngineActionDone, a.Name+" is not running", a.Name+"\n"+askGone)
		case stopPane:
			tell(spec.EngineActionDone, a.Name+"'s pane is closed", a.Name+"\n"+askPane)
		case stopOutside:
			tell(spec.EngineActionRefused, outsideWhy(fl, a.Name), a.Name)
		case stopFailed:
			tell(spec.EngineActionFailed, ui.Died, a.Name+"\n"+strconv.Itoa(code))
		case stopAsk:
			if code := askStop(fl, &s); code != 0 {
				tell(spec.EngineActionFailed, ui.Died, a.Name+"\n"+strconv.Itoa(code))
				continue
			}
			tell(spec.EngineActionDone, "asked "+a.Name+" to stand down", a.Name+"\n"+askedWords(s))
		}
	}
	return 0
}
