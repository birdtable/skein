package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
)

// heldTickets reads agents' tickets from lines, the ledger as read, or from
// readErr where it could not be, and the forge.
func heldTickets(lines []ledger.Line, readErr error) loop.Tickets {
	return func(ctx context.Context, agents []string) map[string]loop.Ticket {
		out := map[string]loop.Ticket{}
		for name, h := range observe.HeldTickets(ctx, agents, lines, readErr, ticketState) {
			out[name] = loop.Ticket(h)
		}
		return out
	}
}
