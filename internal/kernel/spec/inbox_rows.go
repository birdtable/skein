package spec

import (
	"context"
	"time"
)

// A HeldNote is a note the Host of Machine holds for Agent of the fleet
// Project, until the agent's session has taken it: the note, whether it is
// Quiet (told with the notes that wake the agent, waking nothing itself),
// the state Seen of its ticket when it was sent, the focus length Hold it
// waits under, and Handed, when a delivery first handed it out without its
// taking being confirmed, zero where none has. Seq is its mark in the
// agent's inbox, which the writer gives it and orders the inbox by: a
// mark, never a count.
type HeldNote struct {
	Project, Machine, Agent string
	InboxNote
	Seq    int64
	Quiet  bool
	Seen   string
	Hold   string
	Handed time.Time
}

// InboxRows are a fleet's inbox, the notes its Host holds for the agents
// on its machine. HoldNote keeps n, given the agent's next mark (n's Seq
// is not read), and a note held again by its id changes nothing; HeldNotes
// are an agent's, by mark; HandNotes marks
// those of ids handed out at at, keeping the first time; DropNotes lets
// those of ids go, taken or withdrawn. A note the record would not keep is
// ErrRefusedRow, and leaves nothing written.
type InboxRows interface { //nolint:iface // port: the store implements it and the Host calls it, outside this package
	HoldNote(ctx context.Context, n HeldNote) error
	HeldNotes(ctx context.Context, project, machine, agent string) ([]HeldNote, error)
	HandNotes(ctx context.Context, project, machine, agent string, ids []string, at time.Time) error
	DropNotes(ctx context.Context, project, machine, agent string, ids []string) error
}
