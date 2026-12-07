package cmd

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/plan"
)

// The ticket an idle agent holds is the newest its ledger line names,
// open until the forge says closed; one that cannot be read is said so.
//
// What it costs when this fails: an engineer that holds an open ticket reads
// as one with nothing to do, and idle_timeout stands it down.
func TestMarkTicketsReadsTheNewestTicketOfAnIdleAgent(t *testing.T) {
	old := ticketState
	t.Cleanup(func() { ticketState = old })
	forge := map[string]string{"acme/shop#14": "open", "acme/shop#9": "closed|completed"}
	ticketState = func(_ context.Context, ticket string) (string, error) {
		if s, ok := forge[ticket]; ok {
			return s, nil
		}
		return "", errors.New("gh: not found")
	}
	mk := func() plan.Agent {
		a := plan.Agent{Name: "builder-2"}
		a.Effective.IdleTimeout = "10m"
		return a
	}
	idle := plan.Observed{Held: true, State: contract.Idle}
	for _, c := range []struct {
		name         string
		lines        []ledger.Line
		err          error
		ticket, why  string
		unreadSubstr string
	}{
		{name: "open", lines: []ledger.Line{{Agent: "builder-2", Ticket: "acme/shop#9"}, {Agent: "builder-2", Ticket: "acme/shop#14"}}, ticket: "acme/shop#14"},
		{name: "closed", lines: []ledger.Line{{Agent: "builder-2", Ticket: "acme/shop#9"}}},
		{name: "none", lines: []ledger.Line{{Agent: "builder-2", Action: ledger.Started}}},
		{name: "resumed only", lines: []ledger.Line{{Agent: "builder-2", Action: ledger.Resumed}}, unreadSubstr: "started before this ledger"},
		{name: "forge unread", lines: []ledger.Line{{Agent: "builder-2", Ticket: "acme/shop#1"}}, unreadSubstr: "acme/shop#1: gh: not found"},
		{name: "ledger unread", err: errors.New("denied"), unreadSubstr: "the ledger: denied"},
	} {
		w := plan.World{Observed: map[string]plan.Observed{"builder-2": idle}}
		(&crew{Agents: []plan.Agent{mk()}}).MarkTickets(context.Background(), &w, heldTickets(c.lines, c.err))
		o := w.Observed["builder-2"]
		if o.Ticket != c.ticket || o.TicketUnread != c.unreadSubstr {
			t.Errorf("%s: ticket %q, unread %q", c.name, o.Ticket, o.TicketUnread)
		}
	}
}
