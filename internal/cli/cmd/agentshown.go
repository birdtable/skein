package cmd

// What a screen shows of each agent, as a fleet's worker sends it to
// skein-engine after a round read it: its state, its context, its pane
// and what it needs of a person, each as this round read it. A row is of one agent, so
// one that could not be read spoils its own alone.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// EngineShown is the client of what a screen shows of the agents, in a state
// folder; nil where nothing is wired, which sends none.
var EngineShown func(state string) spec.ShownAgents //nolint:gochecknoglobals // the binary's wiring, as EngineReadings

// showRound sends what is shown of the agents a round begun at from read,
// whether or not its world was read whole, and drops the row of each agent
// its roster no longer names. Where folders are due they are read beside the
// rounds (begunTurns.Folders), so no round waits on git for them, and the rows
// go with what they hold. An Engine that is down is told of where the round's
// other rows are sent (rowsAfter).
func (fl *crew) showRound(ctx context.Context, from time.Time) {
	if fl.turns == nil || fl.turns.rows == nil {
		return
	}
	roster := make([]string, 0, len(fl.Roster.Agents))
	for _, a := range fl.Roster.Agents {
		roster = append(roster, a.Name)
	}
	kept := fl.turns.keep(ctx, roster)
	shown, due := fl.shownNow()
	err := errors.Join(kept, fl.turns.show(ctx, shown, due, from))
	if !errors.Is(err, spec.ErrEngineDown) {
		fl.turns.said.Tell(fl.out(), err, "the Engine was not sent what a screen shows of some agents, which the next round sends again: %s", "the Engine is sent what a screen shows of every agent again")
	}
}

// shownNow is what is shown of each agent this round read, and the folders
// whose unsaved work is due (workDue).
func (fl *crew) shownNow() ([]spec.AgentShown, []workFolder) {
	var read []AgentStatus
	for _, a := range fl.report.Agents {
		if fl.readNow(a.Name) {
			read = append(read, a)
		}
	}
	if len(read) == 0 {
		return nil, nil
	}
	var holding func(string) (string, bool)
	var err error
	if x, ok := fl.folds(); ok {
		holding = x.Holding
	} else {
		holding, err = holdsRead(fl.Dirs, fl.Roster.Project)
	}
	seen, unread := seenHeld(fl.Dirs, fl.Roster.Project, read, holding, err)
	out, due := make([]spec.AgentShown, 0, len(read)), []workFolder(nil)
	for i, a := range read {
		s := spec.AgentShown{Agent: a.Name, State: a.shownState(), Context: a.shownContext(), Pane: a.pane}
		need, needs := contract.NeedFor(seen[i])
		if needs || len(unread) == 0 { // else whether it needs a person was not read, and the row keeps what it said
			s.Need = &spec.ShownNeed{Need: string(need), Why: a.needWhy(need, s.State, holding)}
		}
		if i := slices.IndexFunc(fl.Agents, func(p plan.Agent) bool { return p.Name == a.Name }); i >= 0 && fl.turns.workDue(a.Name, a.State) {
			due = append(due, fl.folderOf(loop.Down{Agent: fl.Agents[i], RanAt: a.started}))
		}
		out = append(out, s)
	}
	return out, due
}

// workFolder is an agent's folder, whose unsaved work is to be read, and the
// run that work is of.
type workFolder struct {
	agent, dir string
	instance   bool
	ranAt      time.Time
}

// folderOf is a's folder in the run begun at a.RanAt.
func (fl *crew) folderOf(a loop.Down) workFolder {
	return workFolder{agent: a.Name, dir: workDir(fl, a.Agent), instance: a.Instance, ranAt: a.RanAt}
}

// work is the unsaved work in f as git reads it now.
func (f workFolder) work(ctx context.Context) *spec.ShownWork {
	why, st := lifecycle.Unsaved(ctx, f.dir, f.instance, gitRead)
	w := shownWork(why, spec.Settled{Dirty: st.Dirty, Unpushed: st.Unpushed})
	w.At = f.ranAt
	return w
}

// readWork is the unsaved work in a's folder as git reads it now, in the run
// begun at a.RanAt.
func (fl *crew) readWork(ctx context.Context, a loop.Down) *spec.ShownWork {
	return fl.folderOf(a).work(ctx)
}

// downWork is loop.Crew's DownWork, from the agents' rows. A worker's round
// first reads the folders still to be read since their agents went down,
// before the round's other folders, and says nothing of one that has to wait
// for a later round: its row may be older than its last turn. Any other
// command is commandWork's.
func (fl *crew) downWork(ctx context.Context, down []loop.Down) map[string]*spec.ShownWork {
	if !fl.Watching || fl.turns == nil || fl.turns.rows == nil {
		return fl.commandWork(ctx, down)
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

// commandWork is downWork outside a worker's round: what each agent's row was
// told since its last run, a reading git failed among them, and for the rest
// the folder itself, at most workAnew of them, as in a round. It says nothing
// of one past those, and writes no row, since a dry run reads this too. Rows
// that can't be read, or no Engine, leave every folder to be read here (R5).
func (fl *crew) commandWork(ctx context.Context, down []loop.Down) map[string]*spec.ShownWork {
	rows, err := shownRows(ctx, fl.Dirs, fl.Roster.Project)
	if err != nil {
		rows = nil
	}
	told, work := agentrows.WorkOf(rows), map[string]*spec.ShownWork{}
	var left []loop.Down
	for _, a := range down {
		if w := told[a.Name]; w != nil && !w.At.Before(a.RanAt.Truncate(time.Millisecond)) { // a row's times are held to the millisecond
			work[a.Name] = w
		} else {
			left = append(left, a)
		}
	}
	minute := fleetNow().Truncate(time.Minute)
	slices.SortFunc(left, func(a, b loop.Down) int { return cmp.Compare(turnIn(minute, a.Name), turnIn(minute, b.Name)) })
	for _, a := range left[:min(len(left), workAnew)] {
		work[a.Name] = fl.readWork(ctx, a)
	}
	return work
}

// turnIn is agent's place among the folders the commands of one minute read.
// It is the same for each of them, so a command that plans twice reads the
// same folders, and another the next minute, so none is left out for good.
func turnIn(minute time.Time, agent string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(fmt.Appendf(nil, "%d %s", minute.Unix(), agent)) // a hash's Write never fails
	return h.Sum64()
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
