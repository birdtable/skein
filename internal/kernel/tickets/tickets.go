// Package tickets is where the layers above the adapters read a ticket from,
// and the binary fills in once: a kernel seam.
package tickets

import (
	"cmp"
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// KeptFor is how old a state a reader may answer with: what it read before,
// kept to spare the forge's budget. A state is the ticket's as of up to
// KeptFor ago, so it can predate something sent since.
const KeptFor = 5 * time.Minute

// A Tickets reads a ticket on the forge, and only reads (R8): the layers above the adapters take it from here, and the binary
// fills it in once (Set).
type Tickets interface {
	// State is ticket's state, owner/repo#123, as one word that is the
	// same while it is: open or closed, and the milestone it is on.
	State(ctx context.Context, ticket string) (string, error)
}

var tickets atomic.Pointer[Tickets]

// Set is the Tickets the binary reads tickets with.
func Set(t Tickets) { tickets.Store(&t) }

// Reader is the Tickets set, or one that reads nothing: a ticket
// that cannot be read is unread, never open (R5).
func Reader() Tickets {
	if p := tickets.Load(); p != nil && *p != nil {
		return *p
	}
	return noTickets{}
}

type noTickets struct{}

// State is an error: nothing was set up to read with.
func (noTickets) State(context.Context, string) (string, error) {
	return "", errors.New("no ticket reader is set up")
}

// A Many reads many tickets in one call to the forge (#4013): a reader
// that fills it is asked once for every ticket a sweep needs, not once a
// ticket. A ticket missing from the answer is unread, never open (R5).
type Many interface {
	States(ctx context.Context, tickets []string) (map[string]string, error)
}

// States is each ticket's state, as State says it, from the reader set:
// in one call where it is a Many, else one State a ticket. A ticket it could
// not read is left out, and the first error is returned beside the rest.
func States(ctx context.Context, list []string) (map[string]string, error) {
	r := Reader()
	if m, ok := r.(Many); ok {
		return m.States(ctx, list)
	}
	out := map[string]string{}
	var first error
	for _, t := range list {
		s, err := r.State(ctx, t)
		if err != nil {
			first = cmp.Or(first, err)
			continue
		}
		out[t] = s
	}
	return out, first
}
