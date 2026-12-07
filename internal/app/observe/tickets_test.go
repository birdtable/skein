package observe_test

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/facts/ledger"
)

// An agent the ledger never saw start fresh, and that no line gives a
// ticket, may hold one the ledger does not know, so its ticket is unread and
// it is kept up. A fresh start with no ticket, and a ticket that has since
// closed, leave it free to be stood down.
//
// What it costs when this fails: an agent running from before this ledger is
// stood down in the middle of its ticket, or no idle agent ever is.
func TestAnAgentFromBeforeTheLedgerHasItsTicketUnread(t *testing.T) {
	t.Parallel()
	closed := func(context.Context, string) (string, error) { return "closed|completed", nil }
	const agent = "builder-2"
	for name, c := range map[string]struct {
		lines []ledger.Line
		kept  bool
	}{
		"no line at all":              {kept: true},
		"resumed only":                {lines: []ledger.Line{{Agent: agent, Action: ledger.Resumed}}, kept: true},
		"another agent's fresh start": {lines: []ledger.Line{{Agent: "hub", Action: ledger.Started}}, kept: true},
		"started fresh, no ticket":    {lines: []ledger.Line{{Agent: agent, Action: ledger.Started}}},
		"a later ticket, now closed":  {lines: []ledger.Line{{Agent: agent, Action: ledger.Resumed}, {Agent: agent, Action: ledger.Sent, Ticket: "acme/shop#9"}}},
	} {
		got, kept := observe.HeldTickets(context.Background(), []string{agent}, c.lines, nil, closed)[agent]
		if kept != c.kept || (c.kept && got.Unread != "started before this ledger") {
			t.Errorf("%s: %+v, kept %v, want kept %v", name, got, kept, c.kept)
		}
	}
}
