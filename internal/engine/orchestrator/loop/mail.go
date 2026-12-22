package loop

import (
	"context"
	"time"
)

// A Note is one note held in an agent's inbox, as a round judges it.
type Note struct {
	ID, From, Text string
	At             time.Time
	// Ticket is the ticket the note is about, and Seen its state when the
	// note was sent.
	Ticket, Seen string
	// Sent is a note a person or an agent sent, Quiet one that wakes
	// nothing, and Focused one sent to wait out the operator's focus.
	Sent, Quiet, Focused bool
}

// Judged is the ticket a held note is judged by when it is swept, "" for a
// note no ticket takes out.
func (n Note) Judged() string {
	if n.Quiet || !n.Sent {
		return ""
	}
	return n.Ticket
}

// Held is what one agent's inbox holds, read once.
type Held struct {
	Notes []Note
	// Mark is the inbox line the notes run to.
	Mark int
	// Prompt is the notes as the first prompt of a start.
	Prompt func() string
	// Withheld says whether the operator's focus holds them back at now.
	Withheld func(now time.Time) bool
}

// Out is why a note was taken out unread, by whom and when.
type Out struct {
	Why, By string
	At      time.Time
}

// Mail is the agents' inboxes, the operator's focus and the record of what
// became of a note: what a round takes from the machine for its notes. Each
// write is an act of ctx's step, and ctx's end does not stop it.
type Mail interface {
	Held(project, agent string) (Held, error)
	Drop(ctx context.Context, project, agent, id, why string, at time.Time) error
	Post(ctx context.Context, project, agent string, n Note) error
	Kick(ctx context.Context, project, agent string, at time.Time) error
	// Focus is, by agent, the operator's focus on it, no entry or none
	// where it is not with it, with def the length of a focus typed with none.
	Focus(project string, agents []string, now time.Time, def time.Duration) map[string]Focus
	// Dropped and Released record a note taken out unread, and one
	// delivered after a focus held it.
	Dropped(ctx context.Context, project, agent string, n Note, out Out)
	Released(ctx context.Context, project, agent, id string, held time.Duration, at time.Time)
}
