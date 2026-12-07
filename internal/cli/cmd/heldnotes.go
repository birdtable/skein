package cmd

// A held note goes stale: a lead defers a ticket by a comment, or
// the ticket closes, and the note it sent stays in a parked builder's inbox
// until a start delivers it as work nobody wants. Three things take a note
// out unread, and each is logged and told to the sender:
//
//   - the sender withdraws it (skein send --withdraw), or sends a newer note
//     about the same ticket, which replaces it;
//   - its ticket closed, or moved to another milestone, since it was sent;
//   - it was held past the roster's held_note_ttl, 12h unless it says.
//
// Only a note a person or an agent sent is judged: skein's own notes (a
// watch finding, a stand-down) say what happened and are not work. A ticket
// that cannot be read keeps its note, and says so.

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/plan"
)

// skeinSender is who a note from skein itself says it is from.
const skeinSender = "skein"

// counted is a with the notes held in its inbox counted, for an on-demand
// agent, which a note wakes, once those that went stale are out.
// Only a note an agent or a person sent counts: a watch finding skein filed
// itself waits for the next start and wakes nothing.
func (fl *crew) counted(a plan.Agent) plan.Agent {
	if !a.OnDemand {
		return a
	}
	if fl.SweepOnly != "" && a.Name != fl.SweepOnly {
		return a // a send's plan counts no other agent's notes (only)
	}
	_, n, err := fl.sweep(a.Name)
	if err != nil {
		a.HeldUnread = err.Error()
		return a
	}
	a.Held = n
	return a
}

// sweep takes the notes held for agent that no longer apply out of its
// inbox, and returns how many that would have woken it, and how many still
// wake it: those an agent or a person sent. Under a dry run it says which it
// would drop, writes nothing, and counts them gone.
func (fl *crew) sweep(agent string) (gone, waking int, err error) {
	notes, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, agent)
	if err != nil {
		return 0, 0, err
	}
	ttl, limited := fl.Roster.HeldNoteLimit()
	now := fleetNow()
	states, serr := heldStates(notes)
	for _, n := range notes {
		if n.Quiet || !n.FromSender() {
			continue
		}
		if why := fl.stale(n, now, ttl, limited, states, serr); why != "" && fl.dropHeld(agent, n, why, caller()) {
			gone++
			continue
		}
		waking++
	}
	return gone, waking, nil
}

// stale is why n no longer applies, "" while it does.
func (fl *crew) stale(n inbox.Note, now time.Time, ttl time.Duration, limited bool, states map[string]string, serr error) string {
	if limited && now.Sub(n.At) > ttl {
		return fmt.Sprintf("held %s, past held_note_ttl (%s)", now.Sub(n.At).Round(time.Minute), ttl)
	}
	if n.Ticket == "" {
		return ""
	}
	cur, ok := states[n.Ticket]
	if !ok {
		con.Info("could not read %s, so the note %s about it is kept: %v", n.Ticket, n.ID, cmp.Or(serr, errors.New("no state came back")))
		return ""
	}
	switch {
	case strings.HasPrefix(cur, "closed|"):
		return "its ticket " + n.Ticket + " is closed"
	case n.Seen != "" && cur != n.Seen:
		return fmt.Sprintf("its ticket %s changed state since it was sent (%s, now %s)", n.Ticket, n.Seen, cur)
	}
	return ""
}

// dropHeld takes n out of agent's inbox unread, logs it and tells its
// sender, and says whether n is gone (or would be, under a dry run).
func (fl *crew) dropHeld(agent string, n inbox.Note, why, by string) bool {
	if con.DryRun() {
		con.Info("would drop the note %s from %s to %s, unread: %s", n.ID, n.From, agent, why)
		return true
	}
	at := fleetNow()
	if err := inbox.Drop(fl.Dirs, fl.Roster.Project, agent, n.ID, why, at); err != nil {
		con.Info("could not drop the note %s held for %s: %v", n.ID, agent, err)
		return false
	}
	_ = ledger.Append(fl.Dirs, ledger.DropLine(at, fl.Roster.Project, agent, n.ID, n.From, n.Ticket, why, by)) //nolint:errcheck // the note is out; the ledger line is its record
	con.Info("dropped the note %s from %s to %s, unread: %s", n.ID, n.From, agent, why)
	fl.tellSender(agent, n, why)
	return true
}

// tellSender posts a note, quiet so it wakes nothing, to the agent that
// sent n, saying it was dropped. A sender who is no agent of the roster, the
// operator, reads the ledger and the command's own output.
func (fl *crew) tellSender(agent string, n inbox.Note, why string) {
	if n.From == agent {
		return
	}
	if _, ok := fl.Roster.Agent(n.From); !ok || n.From == formation.Operator {
		return
	}
	at := fleetNow()
	_ = inbox.Post(fl.Dirs, fl.Roster.Project, n.From, inbox.Note{ID: "dropped-" + n.ID, At: at.UTC(), From: skeinSender, Quiet: true, //nolint:errcheck // the drop is logged either way
		Text: fmt.Sprintf("your note %s to %s was dropped unread: %s", n.ID, agent, why)})
}
