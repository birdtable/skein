package cmd

// The command's side of loop.Mail: the inbox, the operator's focus as the
// spool has it, and the ledger.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/talk"
)

// mailbox is loop.Mail in the folders d names. focus is the command's last
// read of the operator's focus, which holdFor and a fleet's read share.
type mailbox struct {
	d     paths.Dirs
	focus *talk.Taken
}

// focusYoung is how long a read of the focus answers for: a send asks as it
// posts its note, and again in the fleet's read a moment later.
var focusYoung = 2 * time.Second //nolint:gochecknoglobals // test seam: a slow run puts a longer one in its place

// taken is project's turn starts at now: the last read where it is young,
// else a read, kept.
func (m mailbox) taken(project string, now time.Time) talk.Taken {
	if age := now.Sub(m.focus.At); m.focus.At.IsZero() || age < 0 || age > focusYoung {
		*m.focus = talk.Take(m.d, project, now)
	}
	return *m.focus
}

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

func (m mailbox) Drop(ctx context.Context, project, agent, id, why string, at time.Time) error {
	return inbox.Drop(ctx, m.d, project, agent, spec.LetGo{IDs: []string{id}, At: at, Why: why})
}

// Post posts what a round tells an agent: its id, sender, words and whether
// it is quiet.
func (m mailbox) Post(ctx context.Context, project, agent string, n loop.Note) error {
	return inbox.Post(ctx, m.d, project, agent, inbox.Note{ID: n.ID, At: n.At, From: n.From, Quiet: n.Quiet, Text: n.Text})
}

func (m mailbox) Kick(ctx context.Context, project, agent string, at time.Time) error {
	return inbox.Kick(ctx, m.d, project, agent, at)
}

func (m mailbox) Focus(project string, agents []string, now time.Time, def time.Duration) map[string]loop.Focus {
	with := map[string]loop.Focus{}
	if def <= 0 {
		return with
	}
	for name, s := range m.taken(project, now).All(agents, now, def) {
		with[name] = loop.Focus{Why: s.Reason(), Until: s.Until}
	}
	return with
}

func (m mailbox) Dropped(ctx context.Context, project, agent string, n loop.Note, out loop.Out) {
	_ = ledger.AppendDone(ctx, m.d, ledger.DropLine(out.At, project, agent, n.ID, n.From, n.Ticket, out.Why, out.By)) //nolint:errcheck // the note is out; the ledger line is its record
}

func (m mailbox) Released(ctx context.Context, project, agent, id string, held time.Duration, at time.Time) {
	_ = ledger.AppendDone(ctx, m.d, ledger.ReleasedLine(at, project, agent, id, held)) //nolint:errcheck // the note is delivered either way
}
