package loop

// The marks a read puts on the agents and the world: what this command asked
// for, what the ledger holds, and each agent's stand-down and tickets.

import (
	"context"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// MarkPastLimit marks each agent with this command's --past-limit.
func (fl *Crew) MarkPastLimit() {
	for i := range fl.Agents {
		fl.Agents[i].PastLimit = fl.PastLimit
	}
}

// MarkAccount marks each roster agent with this command's --account, which
// replaces whatever the roster, the binding or the queue held.
func (fl *Crew) MarkAccount() {
	if fl.Account == "" {
		return
	}
	for i := range fl.Agents {
		if !fl.Agents[i].Instance {
			fl.Agents[i] = fl.Agents[i].OnAccount(fl.Account)
		}
	}
}

// MarkQueuedAccount puts each agent whose start was queued with --account on
// it for the start that runs it, as markFresh does --fresh.
func MarkQueuedAccount(agents []plan.Agent, lines []ledger.Line) {
	for i := range agents {
		if acct := ledger.AccountAsked(lines, agents[i].Name); acct != "" {
			agents[i].Account, agents[i].AccountBy, agents[i].AccountBound = acct, bound.AccountByCommand, false
		}
	}
}

// MarkFresh marks each agent whose start was queued with --fresh, so it is
// fresh when its room comes.
func MarkFresh(agents []plan.Agent, lines []ledger.Line) {
	for i := range agents {
		agents[i].Fresh = agents[i].Fresh || ledger.FreshAsked(lines, agents[i].Name)
	}
}

// MarkClosed marks each exited session whose last line in the log is its
// close, so the plan does not close it again.
func MarkClosed(w *plan.World, lines []ledger.Line) {
	for name, o := range w.Observed {
		if o.Dead && ledger.ClosedSince(lines, name) {
			o.Closed = true
			w.Observed[name] = o
		}
	}
}

// StandingDown reads agent's stand-down request into o: settled,
// idle at its prompt with the request delivered; or refused over unsaved
// work since it last went idle, so it is not asked again until it works.
func (fl *Crew) StandingDown(o *plan.Observed, agent string) {
	r, err := standdown.Read(fl.Dirs, fl.Roster.Project, agent)
	if err != nil {
		return
	}
	o.Settled = o.Held && o.State == contract.Idle && standdown.Delivered(fl.Dirs, fl.Roster.Project, agent, r)
	if at := standdown.RefusedAt(fl.Dirs, fl.Roster.Project, agent, r); !at.IsZero() {
		o.Refusal = true
		o.StoodDownRefused = o.IdleSince.IsZero() || !at.Before(o.IdleSince)
	}
}

// MarkTickets puts the open ticket of each held, idle agent the idle rule
// could stand down on its observation, as
// state reads each.
func (fl *Crew) MarkTickets(ctx context.Context, w *plan.World, lines []ledger.Line, readErr error, state func(context.Context, string) (string, error)) {
	var idle []string
	for _, a := range fl.Agents {
		o := w.Observed[a.Name]
		if o.Held && !o.Dead && a.Effective.IdleTimeout != "" {
			idle = append(idle, a.Name)
		}
	}
	for name, h := range observe.HeldTickets(ctx, idle, lines, readErr, state) {
		o := w.Observed[name]
		o.Ticket, o.TicketUnread = h.Open, h.Unread
		w.Observed[name] = o
	}
}
