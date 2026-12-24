package cmd

// A person's fleet start through the Engine, said as it goes: the fleet and
// its count before anything acts, a line an agent as its start lands, then the
// count of what came of them.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// startLines is one fleet start's lines. lead is each agent's lead, waits
// what each start waited for, width the names' column, fell the agents whose
// start failed, held those queued, and warnings the plan's, counted. last is
// the agent of the row said last, and beside what failed beside the start of an
// agent that has no row yet.
type startLines struct {
	lead, waits map[string]string
	width       int
	fell, held  []string
	warnings    int
	up          int // the starts that took
	last        string
	beside      []sideStep
}

// A sideStep is a step beside agent's start that failed, as its line says it.
type sideStep struct{ agent, says string }

// startsAloud is whether a fleet start is said in these lines: one a person or an
// agent typed that the Engine's worker applies. A preview, the worker's own
// run, a start with no Engine and a plan that read too little to start anything
// print the plan, and --quiet and --json the closing words: the app runs a start
// with --json and reads them.
func startsAloud(ctx context.Context, fl *crew, p plan.Plan) bool {
	return !con.DryRun() && !ui.Run.Quiet && !ui.Run.JSON && !p.Blind() && commandOf(ctx) == nil && commandDoor(ctx, fl) != nil
}

// startingLines says the fleet, its count and what p can't start, and gives the
// lines p's starts are said by.
func startingLines(fl *crew, p plan.Plan) *startLines {
	s := &startLines{lead: map[string]string{}, waits: map[string]string{}, width: len("Engine"), warnings: len(ui.Fold(p.Warnings))}
	for _, a := range fl.Agents {
		s.lead[a.Name] = a.Parent
	}
	for _, a := range p.Actions {
		if a.Starts() || a.Do == plan.Queued || a.Do == plan.Wait || a.Do == plan.Refused {
			s.width = max(s.width, len(a.Agent))
		}
		if a.Do == plan.Wait {
			s.waits[a.Agent] = s.lead[a.Agent]
		}
	}
	con.Log("%s: starting the fleet, %s", fl.Roster.Project, plural(len(fl.Agents), "agent", "agents"))
	con.Log("")
	every := func(string) bool { return true }
	printFindings(con, p, every)
	folds := blockedFolds(p.Actions)
	for _, a := range p.Actions {
		switch a.Do {
		case plan.Blocked:
			printBlocked(con, a, folds, every)
		case plan.Refused:
			s.row(a.Agent, con.Bad("✗")+" refused: "+a.Reason)
		}
	}
	printNotes(con, p, every, nil)
	return s
}

// row says text beside name, its next lines under its first.
func (s *startLines) row(name, text string) {
	sayBeside(name, s.width+3, 2, text) // 2 is the mark's
}

// agentRow is row for name's start, with under, a line each, and what failed
// beside it.
func (s *startLines) agentRow(name, text string, under ...string) {
	s.row(name, text)
	for _, b := range s.beside {
		if b.agent == name {
			under = append(under, b.says)
		}
	}
	for _, line := range under {
		s.row("", "  "+line)
	}
	s.beside = slices.DeleteFunc(s.beside, func(b sideStep) bool { return b.agent == name })
	s.last = name
}

// sideFailed keeps a step beside agent's start that failed for the agent's row,
// or says it under that row where it is the last one said.
func (s *startLines) sideFailed(agent, reason string) {
	step, why, _ := strings.Cut(reason, ": ")
	if did := map[string]string{
		plan.Arm: "arming its repo's push hooks", plan.Park: "pausing it to make room", plan.Sleep: "stopping it while idle",
	}[step]; did != "" {
		reason = did + ": " + why
	}
	if says := "not done: " + reason; s.last == agent {
		s.row("", "  "+says)
	} else {
		s.beside = append(s.beside, sideStep{agent, says})
	}
}

// engine says the Engine is up, and whether it starts at login.
func (s *startLines) engine(ctx context.Context) {
	login := atLoginLine(ctx)
	if login == loginOff && loginService() != nil {
		login += " (" + names.Expand(names.Tool+" {engine} enable") + ")"
	}
	s.row("Engine", con.Good("✓")+" up · "+strings.ToLower(login[:1])+login[1:])
}

// whyNotStarted is why a start did not go, from a failed line's reason: the
// start's own failure, or a step's that it needed, which nothing else says.
// False is a step beside the start, as arming hooks or telling its lead: the
// start went on.
func whyNotStarted(reason string) (string, bool) {
	step, why, _ := strings.Cut(reason, ": ")
	if startFailed(reason) {
		return why, true
	}
	return reason, slices.Contains([]string{plan.Clone, plan.Worktree, plan.Include}, step)
}

// landed says x where it is an agent's start that took or failed, and is
// whether nothing more is to be said of it. A queued one waits for the end.
func (s *startLines) landed(x spec.EngineAction) bool {
	verb, _, _ := strings.Cut(x.Action, " ")
	switch {
	case x.Agent == "":
		return false
	case enginecmd.Queue(x):
		s.held = append(s.held, x.Agent)
		return true
	case x.Outcome == spec.EngineActionFailed:
		why, fell := whyNotStarted(x.Reason)
		if !fell {
			s.sideFailed(x.Agent, x.Reason)
			return true
		}
		s.fell = append(s.fell, x.Agent)
		s.agentRow(x.Agent, con.Bad("✗")+" didn't start: "+strings.TrimSuffix(why, ".")+".", "Trying again is safe.") // as its reason line says it: retry: safe
		return true
	case x.Outcome != spec.EngineActionDone:
		return false
	case verb == ledger.Resumed:
		s.agentRow(x.Agent, con.Good("✓")+" started, resumed its conversation")
	case verb == ledger.Started:
		after := ""
		if lead := s.waits[x.Agent]; lead != "" {
			after = " once " + lead + " was ready"
		}
		s.agentRow(x.Agent, con.Good("✓")+" started"+after)
	default:
		return false
	}
	s.up++
	return true
}

// says is whether x is one landed says, and the closing words don't again.
func (s *startLines) says(x spec.EngineAction) bool {
	return x.Agent != "" && (enginecmd.Queue(x) || x.Outcome == spec.EngineActionFailed)
}

// end says who waits on a lead whose start failed, what failed beside the start
// of an agent no row was said of, and e's count as the last line, with what to type next where there is one.
func (s *startLines) end(e ui.Ending) {
	for _, name := range s.held {
		if lead := s.lead[name]; slices.Contains(s.fell, lead) {
			s.agentRow(name, con.Note("·")+" queued: starts by itself once "+lead+" is up")
		}
	}
	for _, b := range s.beside { // of agents with no row of their own
		s.row(b.agent, con.Note("·")+" "+b.says)
	}
	line := e.What()
	if rest, ok := strings.CutPrefix(line, fmt.Sprintf("started %d; ", s.up)); ok {
		line = startedWords(s.up, 0)
		if rest != rosterRuns {
			line += ". " + rest
		}
	}
	if len(s.fell) > 0 && e.Next() != "" {
		line += ".   " + e.Next()
	}
	if s.warnings > 0 {
		line += ".  " + plural(s.warnings, "warning", "warnings")
	}
	con.Log("")
	con.Log("%s", line)
	if e.Reason() == reasons.CauseQueued { // the count says it, and nothing failed: no reason line
		e = e.Because("")
	}
	ui.Ended.Store(&e) // the run log's word: the line above is the ending's
}
