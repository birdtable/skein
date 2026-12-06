package cmd

// A sweep reads its notes' tickets in one call, and a send sweeps only the
// agent it sends to (#4013): every skein send is a process of its own, and
// a call a held note, for every on-demand agent, ran the shared API budget
// to 0 with two fleets sending.

import (
	"cmp"
	"context"
	"slices"

	"github.com/birdtable/skein/internal/kernel/tickets"
)

// ticketState is a ticket's state as one comparable word; the tests hand
// it a made-up one. heldStates asks it a ticket at a time only where the
// reader set reads one at a time.
var ticketState = func(ctx context.Context, ticket string) (string, error) { //nolint:gochecknoglobals // the tests' seam, moved from heldnotes.go
	return tickets.Reader().State(ctx, ticket)
}

// heldStates is the state of each ticket notes are judged by, in one call
// to the forge where its reader can; a ticket left out could not be read,
// and err says why.
func heldStates[N interface{ Judged() string }](notes []N) (map[string]string, error) {
	var list []string
	for _, n := range notes {
		if t := n.Judged(); t != "" && !slices.Contains(list, t) {
			list = append(list, t)
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	ctx := context.Background() //nolint:forbidigo // a sweep is handed no context, as heldnotes.go's read was not
	if _, many := tickets.Reader().(tickets.Many); many {
		return tickets.States(ctx, list)
	}
	out := map[string]string{}
	var first error
	for _, t := range list {
		s, err := ticketState(ctx, t)
		if err != nil {
			first = cmp.Or(first, err)
			continue
		}
		out[t] = s
	}
	return out, first
}

// sweepFor is a send's sweep of name's notes; the read that follows it
// sweeps no other agent's, whose counts a send's plan never reads (only).
func (fl *crew) sweepFor(name string) (gone, waking int, err error) {
	fl.sweepOnly = name
	return fl.sweep(name)
}
