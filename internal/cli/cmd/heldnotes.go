package cmd

// The command's side of loop.Mail: the inbox, the operator's focus as the
// spool has it, and the ledger.

import (
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/talk"
)

// mailbox is loop.Mail in the folders d names.
type mailbox struct{ d paths.Dirs }

func (m mailbox) Held(project, agent string) (loop.Held, error) {
	notes, mark, err := inbox.Held(m.d, project, agent)
	if err != nil {
		return loop.Held{}, err
	}
	held := loop.Held{Mark: mark, Prompt: func() string { return inbox.Wake(notes) },
		Withheld: func(now time.Time) bool { return talk.Withholds(m.d, project, agent, notes, now) }}
	for _, n := range notes {
		held.Notes = append(held.Notes, loop.Note{ID: n.ID, From: n.From, Text: n.Text, At: n.At, Ticket: n.Ticket, Seen: n.Seen,
			Sent: n.FromSender(), Quiet: n.Quiet, Focused: n.Hold != ""})
	}
	return held, nil
}

func (m mailbox) Drop(project, agent, id, why string, at time.Time) error {
	return inbox.Drop(m.d, project, agent, id, why, at)
}

// Post posts what a round tells an agent: its id, sender, words and whether
// it is quiet.
func (m mailbox) Post(project, agent string, n loop.Note) error {
	return inbox.Post(m.d, project, agent, inbox.Note{ID: n.ID, At: n.At, From: n.From, Quiet: n.Quiet, Text: n.Text})
}

func (m mailbox) Kick(project, agent string, at time.Time) error {
	return inbox.Kick(m.d, project, agent, at)
}

func (m mailbox) Focus(project string, agents []string, now time.Time, def time.Duration) map[string]loop.Focus {
	with := map[string]loop.Focus{}
	for name, s := range talk.ReadAll(m.d, project, agents, now, def) {
		with[name] = loop.Focus{Why: s.Reason(), Until: s.Until}
	}
	return with
}

func (m mailbox) Dropped(project, agent string, n loop.Note, why, by string, at time.Time) {
	_ = ledger.Append(m.d, ledger.DropLine(at, project, agent, n.ID, n.From, n.Ticket, why, by)) //nolint:errcheck // the note is out; the ledger line is its record
}

func (m mailbox) Released(project, agent, id string, held time.Duration, at time.Time) {
	_ = ledger.Append(m.d, ledger.ReleasedLine(at, project, agent, id, held)) //nolint:errcheck // the note is delivered either way
}
