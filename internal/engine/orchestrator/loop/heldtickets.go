package loop

// A sweep reads its notes' tickets in one call, and a send sweeps only the
// agent it sends to: every skein send is a process of its own, and
// a call a held note, for every on-demand agent, ran the shared API budget
// to 0 with two fleets sending.

import (
	"cmp"
	"context"
	"slices"

	"github.com/birdtable/skein/internal/kernel/tickets"
)

// heldStates is the state of each ticket notes are judged by, in one call
// to the forge where its reader can; a ticket left out could not be read,
// and err says why.
func heldStates[N interface{ Judged() string }](notes []N, one func(context.Context, string) (string, error)) (map[string]string, error) {
	var list []string
	for _, n := range notes {
		if t := n.Judged(); t != "" && !slices.Contains(list, t) {
			list = append(list, t)
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	ctx := context.Background() //nolint:forbidigo // a sweep is handed no context
	if _, many := tickets.Reader().(tickets.Many); many {
		return tickets.States(ctx, list)
	}
	out := map[string]string{}
	var first error
	for _, t := range list {
		s, err := one(ctx, t)
		if err != nil {
			first = cmp.Or(first, err)
			continue
		}
		out[t] = s
	}
	return out, first
}
