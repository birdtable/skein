package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/plan"
)

// markTickets puts the open ticket of each held, idle agent the idle rule
// could stand down on its observation.
func (fl *crew) markTickets(w *plan.World, lines []ledger.Line, readErr error) {
	var idle []string
	for _, a := range fl.agents {
		o := w.Observed[a.Name]
		if o.Held && !o.Dead && a.Effective.IdleTimeout != "" {
			idle = append(idle, a.Name)
		}
	}
	for name, h := range observe.HeldTickets(context.Background(), idle, lines, readErr, ticketState) {
		o := w.Observed[name]
		o.Ticket, o.TicketUnread = h.Open, h.Unread
		w.Observed[name] = o
	}
}
