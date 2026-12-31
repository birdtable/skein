package cmd

// What a screen shows of each agent, as a fleet's worker sends it to
// skein-engine after a round read it: its state, its context and what it
// needs of a person, each as this round read it. A row is of one agent, so
// one that could not be read spoils its own alone.

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineShown is the client of what a screen shows of the agents, in a state
// folder; nil where nothing is wired, which sends none.
var EngineShown func(state string) spec.ShownAgents //nolint:gochecknoglobals // the binary's wiring, as EngineReadings

// showRound sends what is shown of the agents a round begun at from read,
// whether or not its world was read whole. An Engine that is down is told of
// where the round's other rows are sent (rowsAfter).
func (fl *crew) showRound(ctx context.Context, from time.Time) {
	if fl.turns == nil || fl.turns.rows == nil {
		return
	}
	if err := fl.turns.show(ctx, fl.shownNow(), from); !errors.Is(err, spec.ErrEngineDown) {
		fl.turns.said.Tell(fl.out(), err, "the Engine was not sent what a screen shows of some agents, which the next round sends again: %s", "the Engine is sent what a screen shows of every agent again")
	}
}

// shownNow is what is shown of each agent this round read.
func (fl *crew) shownNow() []spec.AgentShown {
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
		s := spec.AgentShown{Agent: a.Name, State: a.shownState(), Context: a.shownContext()}
		need, needs := contract.NeedFor(seen[i])
		if needs || len(unread) == 0 { // else whether it needs a person was not read, and the row keeps what it said
			s.Need = &spec.ShownNeed{Need: string(need), Why: a.needWhy(need, s.State, holding)}
		}
		out = append(out, s)
	}
	return out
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
