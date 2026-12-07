package loop

// The marks a read puts on the agents and the world: what this command asked
// for, what the ledger holds, and each agent's stand-down and tickets.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/plan"
)

// Asked is what the log of past actions holds of an agent, which the command
// hands in.
type Asked interface {
	// Closed is whether the agent's last line is its session's close.
	Closed(agent string) bool
	// Fresh is whether its queued start asked for a fresh session.
	Fresh(agent string) bool
	// Account is the account its queued start asked for, "" for none.
	Account(agent string) string
}

// A StandDown is what is on record of an agent's stand-down request.
type StandDown struct {
	// Delivered is whether the request reached the agent, read when asked.
	Delivered func() bool
	// RefusedAt is when a stop was last refused over it, zero for never.
	RefusedAt time.Time
}

// A Ticket is an agent's open ticket, or why it could not be read.
type Ticket struct{ Open, Unread string }

// Tickets reads the tickets of agents. One with none, or a closed one, is not
// in the answer.
type Tickets func(ctx context.Context, agents []string) map[string]Ticket

// MarkPastLimit marks each agent with this command's --past-limit.
func (c *Crew) MarkPastLimit() {
	for i := range c.Agents {
		c.Agents[i].PastLimit = c.PastLimit
	}
}

// MarkAccount marks each roster agent with this command's --account, which
// replaces whatever the roster, the binding or the queue held.
func (c *Crew) MarkAccount() {
	if c.Account == "" {
		return
	}
	for i := range c.Agents {
		if !c.Agents[i].Instance {
			c.Agents[i] = c.Agents[i].OnAccount(c.Account)
		}
	}
}

// MarkQueuedAccount puts each agent whose start was queued with --account on
// it for the start that runs it, as MarkFresh does --fresh.
func MarkQueuedAccount(agents []plan.Agent, asked Asked) {
	for i := range agents {
		if acct := asked.Account(agents[i].Name); acct != "" {
			agents[i] = agents[i].QueuedOn(acct)
		}
	}
}

// MarkFresh marks each agent whose start was queued with --fresh, so it is
// fresh when its room comes.
func MarkFresh(agents []plan.Agent, asked Asked) {
	for i := range agents {
		agents[i].Fresh = agents[i].Fresh || asked.Fresh(agents[i].Name)
	}
}

// MarkClosed marks each exited session whose last line in the log is its
// close, so the plan does not close it again.
func MarkClosed(w *plan.World, asked Asked) {
	for name, o := range w.Observed {
		if o.Dead && asked.Closed(name) {
			o.Closed = true
			w.Observed[name] = o
		}
	}
}

// StandingDown puts an agent's stand-down request on o: settled, idle at its
// prompt with the request delivered; or refused over unsaved work since it
// last went idle, so it is not asked again until it works.
func (c *Crew) StandingDown(o *plan.Observed, s StandDown) {
	o.Settled = o.HeldIdle() && s.Delivered()
	if at := s.RefusedAt; !at.IsZero() {
		o.Refusal = true
		o.StoodDownRefused = o.IdleSince.IsZero() || !at.Before(o.IdleSince)
	}
}

// MarkTickets puts the open ticket of each held, idle agent the idle rule
// could stand down on its observation, as tickets reads them.
func (c *Crew) MarkTickets(ctx context.Context, w *plan.World, tickets Tickets) {
	var idle []string
	for _, a := range c.Agents {
		o := w.Observed[a.Name]
		if o.Held && !o.Dead && a.Effective.IdleTimeout != "" {
			idle = append(idle, a.Name)
		}
	}
	for name, h := range tickets(ctx, idle) {
		o := w.Observed[name]
		o.Ticket, o.TicketUnread = h.Open, h.Unread
		w.Observed[name] = o
	}
}
