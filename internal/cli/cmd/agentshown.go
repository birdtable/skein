package cmd

// What a screen shows of each agent, as a fleet's worker sends it to
// skein-engine after a round read it: its state, its context, its pane
// and what it needs of a person, each as this round read it. A row is of one agent, so
// one that could not be read spoils its own alone.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// EngineShown is the client of what a screen shows of the agents, in a state
// folder; nil where nothing is wired, which sends none.
var EngineShown func(state string) spec.ShownAgents //nolint:gochecknoglobals // the binary's wiring, as EngineReadings

// showRound sends what is shown of the agents a round begun at from read,
// whether or not its world was read whole, and drops the row of each agent
// its roster no longer names. An Engine that is down is told of
// where the round's other rows are sent (rowsAfter).
func (fl *crew) showRound(ctx context.Context, from time.Time) {
	if fl.turns == nil || fl.turns.rows == nil {
		return
	}
	roster := make([]string, 0, len(fl.Roster.Agents))
	for _, a := range fl.Roster.Agents {
		roster = append(roster, a.Name)
	}
	if err := errors.Join(fl.turns.keep(ctx, roster), fl.turns.show(ctx, fl.shownNow(ctx), from)); !errors.Is(err, spec.ErrEngineDown) {
		fl.turns.said.Tell(fl.out(), err, "the Engine was not sent what a screen shows of some agents, which the next round sends again: %s", "the Engine is sent what a screen shows of every agent again")
	}
}

// shownNow is what is shown of each agent this round read, with its unsaved
// work where that is due (workDue).
func (fl *crew) shownNow(ctx context.Context) []spec.AgentShown {
	var read []AgentStatus
	for _, a := range fl.report.Agents {
		if fl.readNow(a.Name) {
			read = append(read, a)
		}
	}
	if len(read) == 0 {
		return nil
	}
	var holding func(string) (string, bool)
	var err error
	if x, ok := fl.folds(); ok {
		holding = x.Holding
	} else {
		holding, err = holdsRead(fl.Dirs, fl.Roster.Project)
	}
	seen, unread := seenHeld(fl.Dirs, fl.Roster.Project, read, holding, err)
	out := make([]spec.AgentShown, 0, len(read))
	for i, a := range read {
		s := spec.AgentShown{Agent: a.Name, State: a.shownState(), Context: a.shownContext(), Pane: a.pane}
		need, needs := contract.NeedFor(seen[i])
		if needs || len(unread) == 0 { // else whether it needs a person was not read, and the row keeps what it said
			s.Need = &spec.ShownNeed{Need: string(need), Why: a.needWhy(need, s.State, holding)}
		}
		if i := slices.IndexFunc(fl.Agents, func(p plan.Agent) bool { return p.Name == a.Name }); i >= 0 && fl.turns.workDue(a.Name, a.State) {
			s.Work = fl.readWork(ctx, fl.Agents[i])
		}
		out = append(out, s)
	}
	return out
}

// readWork is the unsaved work in a's folder as git reads it now.
func (fl *crew) readWork(ctx context.Context, a plan.Agent) *spec.ShownWork {
	why, st := lifecycle.Unsaved(ctx, workDir(fl, a), a.Instance, gitRead)
	return shownWork(why, spec.Settled{Dirty: st.Dirty, Unpushed: st.Unpushed})
}

// downWork is loop.Crew's DownWork, from the agents' rows. A worker's round
// first reads the folders still to be read since their agents went down,
// before the round's other folders, and says nothing of one that has to wait
// for a later round: its row may be older than its last turn. Any other
// command reads no folder. Rows that can't be read say nothing (R5).
func (fl *crew) downWork(ctx context.Context, down []plan.Agent) map[string]*spec.ShownWork {
	if !fl.Watching || fl.turns == nil || fl.turns.rows == nil {
		rows, err := shownRows(ctx, fl.Dirs, fl.Roster.Project)
		if err != nil {
			return nil
		}
		return agentrows.WorkOf(rows)
	}
	read, waits := map[string]*spec.ShownWork{}, []string{}
	for _, a := range down {
		switch due, now := fl.turns.downDue(a.Name); {
		case now:
			read[a.Name] = fl.readWork(ctx, a)
			if w := read[a.Name]; w.Dirty != nil && w.Unpushed != nil {
				fl.turns.downRead(a.Name)
			}
		case due:
			waits = append(waits, a.Name)
		}
	}
	work := fl.turns.workOf(ctx, read)
	for _, a := range waits {
		delete(work, a)
	}
	return work
}

// shownWork is what was counted of an agent's unsaved work, for its row, why
// being what a stop would refuse it over.
func shownWork(why string, s spec.Settled) *spec.ShownWork {
	if s.Dirty == nil || s.Unpushed == nil {
		why = cmp.Or(why, "its folder is no git repository")
	}
	return &spec.ShownWork{Dirty: s.Dirty, Unpushed: s.Unpushed, Why: why}
}

// Found is loop.Closing's: what a stop just read goes to agent's row. A row
// not taken keeps what its last turn's end left, and the stop goes by its
// own reading.
func (m standing) Found(ctx context.Context, agent, why string, s spec.Settled) {
	if EngineShown == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	_ = EngineShown(m.fl.Dirs.State).ShowAgents(ctx, m.fl.Roster.Project, []spec.AgentShown{{Agent: agent, Work: shownWork(why, s)}}) //nolint:errcheck // as above
}

// shownState is a's state for its row. A state decided after its session was
// read, such as a list no home gave, has that reading's why and no more.
func (a *AgentStatus) shownState() *spec.ShownState {
	if a.shown.State != a.State {
		return &spec.ShownState{State: a.State, Why: a.Why, Source: a.Source}
	}
	s := a.shown
	s.Why = a.Why
	return &s
}

// shownContext is a's context for its row, unread with its why.
func (a *AgentStatus) shownContext() *spec.ShownContext {
	c := &spec.ShownContext{Used: a.Context, Limit: a.ContextLimit}
	if c.Used == nil {
		c.Why = cmp.Or(a.contextWhy, "its context was not read")
	}
	return c
}

// needWhy is why a needs need: what it waits on, or the hold on its start.
func (a *AgentStatus) needWhy(need contract.Need, s *spec.ShownState, holding func(agent string) (string, bool)) string {
	switch {
	case need == "":
		return ""
	case s.State == string(contract.WaitingOnYou):
		return cmp.Or(s.Asks, s.Note)
	case need == contract.NeedStalled:
		return "it holds a job slot that has used no CPU time for its limit"
	case holding != nil:
		reason, _ := holding(a.Name)
		return observe.QueuedWhy(reason)
	}
	return ""
}
