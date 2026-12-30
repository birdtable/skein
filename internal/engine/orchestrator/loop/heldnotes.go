package loop

// A held note goes stale: a lead defers a ticket by a comment, or
// the ticket closes, and the note it sent stays in a parked builder's inbox
// until a start delivers it as work nobody wants. Three things take a note
// out unread, and each is logged and told to the sender:
//
//   - the sender withdraws it (skein send --withdraw), or sends a newer note
//     about the same ticket, which replaces it;
//   - its ticket closed, or moved to another milestone, since it was sent:
//     a ticket already closed when the note was sent, a landed pull request
//     the note points at, keeps it, and so does a ticket not read then. A
//     note younger than tickets.KeptFor is not judged by its ticket, whose
//     state may be read from before the note;
//   - it was held past the roster's held_note_ttl, 12h unless it says.
//
// Only a note a person or an agent sent is judged: skein's own notes (a
// watch finding, a stand-down) say what happened and are not work. A ticket
// that cannot be read keeps its note, and says so.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/tickets"
	"github.com/birdtable/skein/internal/plan"
)

// skeinSender is who a note from skein itself says it is from.
const skeinSender = "skein"

// closed begins a closed ticket's state (tickets.Tickets).
const closed = "closed|"

// Counted is a with the notes held in its inbox counted, for an on-demand
// agent, which a note wakes, once those that went stale are out.
// Only a note an agent or a person sent counts: a watch finding skein filed
// itself waits for the next start and wakes nothing.
func (c *Crew) Counted(ctx context.Context, a plan.Agent) plan.Agent {
	if !a.OnDemand {
		return a
	}
	if c.SweepOnly != "" {
		// a send's plan counts no other agent's notes (only), and its own
		// agent's count is the send's sweep's (SweepFor)
		return a
	}
	if c.among != nil && !slices.Contains(c.among.names, a.Name) {
		// a read of other agents: a note to a wakes a read of its own
		a.Held, a.HeldUnread = c.among.was[a.Name].Held, c.among.was[a.Name].HeldUnread
		return a
	}
	s, err := c.sweep(ctx, a.Name)
	if err != nil {
		a.HeldUnread = err.Error()
		return a
	}
	a.Held = s.waking
	return a
}

// SweepFor is a send's sweep of name's notes, its one read of them: how
// many it took out, and how many still wait, as Pending counts them, those
// it took out left out under a dry run too. The reads that follow it read no
// agent's notes (SweepOnly).
func (c *Crew) SweepFor(ctx context.Context, name string) (gone, left int, err error) {
	c.SweepOnly = name
	s, err := c.sweep(ctx, name)
	return s.gone, s.left, err
}

// swept is what a sweep of one agent's notes came to: how many it took out
// that would have woken it, how many still wake it (those an agent or a
// person sent), and how many still wait, skein's own among them, as
// Pending counts them.
type swept struct{ gone, waking, left int }

// sweep takes the notes held for agent that no longer apply out of its
// inbox. Under a dry run it says which it would drop, writes nothing, and
// counts them gone.
func (c *Crew) sweep(ctx context.Context, agent string) (s swept, err error) {
	held, err := c.Mail.Held(c.Roster.Project, agent)
	if err != nil {
		return s, err
	}
	ttl, limited := c.Roster.HeldNoteLimit()
	now := c.Now()
	states, serr := heldStates(ctx, held.Notes, c.TicketState)
	for _, n := range held.Notes {
		if n.Quiet {
			continue
		}
		if !n.Sent {
			s.left++
			continue
		}
		if why := c.stale(n, now, ttl, limited, states, serr); why != "" && c.dropHeld(ctx, agent, n, why) {
			s.gone++
			continue
		}
		s.waking++
		s.left++
	}
	return s, nil
}

// stale is why n no longer applies, "" while it does.
func (c *Crew) stale(n Note, now time.Time, ttl time.Duration, limited bool, states map[string]string, serr error) string {
	if limited && now.Sub(n.At) > ttl {
		return fmt.Sprintf("held %s, past held_note_ttl (%s)", now.Sub(n.At).Round(time.Minute), ttl)
	}
	if n.Ticket == "" || now.Sub(n.At) < tickets.KeptFor {
		return "" // a younger note's ticket may be read as it was before the note was sent
	}
	cur, ok := states[n.Ticket]
	if !ok {
		c.Say("could not read %s, so the note %s about it is kept: %v", n.Ticket, n.ID, cmp.Or(serr, errors.New("no state came back")))
		return ""
	}
	switch {
	case n.Seen == "":
		return "" // its ticket was not read when it was sent, so no change since can be told
	case strings.HasPrefix(cur, closed) && !strings.HasPrefix(n.Seen, closed):
		return "its ticket " + n.Ticket + " closed since it was sent"
	case cur != n.Seen:
		return fmt.Sprintf("its ticket %s changed state since it was sent (%s, now %s)", n.Ticket, n.Seen, cur)
	}
	return ""
}

// dropHeld takes n out of agent's inbox unread, logs it and tells its
// sender, all one act of ctx's step, and says whether n is gone (or would
// be, under a dry run).
func (c *Crew) dropHeld(ctx context.Context, agent string, n Note, why string) bool {
	if c.Dry() {
		c.Say("would drop the note %s from %s to %s, unread: %s", n.ID, n.From, agent, why)
		return true
	}
	at := c.Now()
	if err := step.Act(ctx, func(ctx context.Context) error {
		if err := c.Mail.Drop(ctx, c.Roster.Project, agent, n.ID, why, at); err != nil {
			return err
		}
		c.Mail.Dropped(ctx, c.Roster.Project, agent, n, Out{Why: why, By: plan.BySkein, At: at}) // its rule dropped it, whoever ran the command
		c.tellSender(ctx, agent, n, why)
		return nil
	}); err != nil {
		c.Say("could not drop the note %s held for %s: %v", n.ID, agent, err)
		return false
	}
	c.Say("dropped the note %s from %s to %s, unread: %s", n.ID, n.From, agent, why)
	return true
}

// tellSender posts a note, quiet so it wakes nothing, to the agent that
// sent n, saying it was dropped. A sender who is no agent of the roster, the
// operator, reads the ledger and the command's own output.
func (c *Crew) tellSender(ctx context.Context, agent string, n Note, why string) {
	if n.From == agent {
		return
	}
	if _, ok := c.Roster.Agent(n.From); !ok || n.From == roster.Operator {
		return
	}
	at := c.Now()
	_ = c.Mail.Post(ctx, c.Roster.Project, n.From, Note{ID: "dropped-" + n.ID, At: at.UTC(), From: skeinSender, Quiet: true, //nolint:errcheck // the drop is logged either way
		Text: fmt.Sprintf("your note %s to %s was dropped unread: %s", n.ID, agent, why)})
}
