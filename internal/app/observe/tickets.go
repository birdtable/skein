package observe

// The ticket an agent holds, for the idle rule. It is the one on the
// agent's newest ledger line that names one (skein run and skein send write
// it from a dispatch's issue url), open until the forge says it is closed. A
// ticket that could not be read holds the agent too, and says why.

import (
	"context"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// HeldTicket is what one agent holds: Open is its ticket while it is not
// closed, and Unread why the ledger or the forge could not say.
type HeldTicket struct{ Open, Unread string }

// ticketsAtOnce is how many tickets are asked of the forge at once: each is
// a call to the forge, about a second on a loaded Mac, and a fleet's idle agents
// asked in turn took 9 s of every send and park (#3862).
const ticketsAtOnce = 8

// HeldTickets reads the tickets of agents from lines, the ledger as read, or
// from readErr where it could not be. state is the forge's word for a ticket,
// which starts "closed|" once it is, asked ticketsAtOnce at a time. An agent
// with no ticket, or a closed one, is not in the answer, once the ledger saw
// it start fresh. One with neither was started before this ledger, which
// cannot say what it holds, so its ticket is unread: a resume is not such a
// start.
func HeldTickets(ctx context.Context, agents []string, lines []ledger.Line, readErr error, state func(context.Context, string) (string, error)) map[string]HeldTicket {
	out := map[string]HeldTicket{}
	if readErr != nil {
		for _, name := range agents {
			out[name] = HeldTicket{Unread: "the ledger: " + readErr.Error()}
		}
		return out
	}
	newest := map[string]string{}
	for _, name := range agents {
		newest[name] = ""
	}
	fresh := map[string]bool{}
	for _, l := range lines {
		if l.Action == ledger.Started {
			fresh[l.Agent] = true
		}
		if _, ok := newest[l.Agent]; ok && l.Ticket != "" {
			newest[l.Agent] = l.Ticket
		}
	}
	for name, ticket := range newest {
		if ticket == "" && !fresh[name] {
			out[name] = HeldTicket{Unread: "started before this ledger"}
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	room := make(chan struct{}, ticketsAtOnce)
	for name, ticket := range newest {
		if ticket == "" {
			continue
		}
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			cur, err := state(ctx, ticket)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				out[name] = HeldTicket{Unread: ticket + ": " + err.Error()}
			case !strings.HasPrefix(cur, "closed|"):
				out[name] = HeldTicket{Open: ticket}
			}
		})
	}
	wg.Wait()
	return out
}
