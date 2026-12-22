package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/tickets"
)

// ticketState is a ticket's state as one comparable word; the tests hand
// it a made-up one.
var ticketState = func(ctx context.Context, ticket string) (string, error) { //nolint:gochecknoglobals // the tests' seam
	return tickets.Reader().State(ctx, ticket)
}

// asked is fl with what the round's code takes from the command: where it
// prints, whether it is a dry run, who runs it and how a ticket is read.
func asked(fl *crew) *crew {
	fl.Say, fl.Dry = func(f string, a ...any) { fl.out().Info(f, a...) }, func() bool { return fl.out().DryRun() }
	fl.By, fl.TicketState, fl.Mail, fl.Start, fl.Stand = caller(), ticketState, mailbox{fl.Dirs, &fl.focus}, starting{fl}, standing{fl}
	fl.Again = fl.again
	return reportsAs(fl)
}
