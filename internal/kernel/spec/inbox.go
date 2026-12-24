package spec

// The note to an agent, as the commands beyond the inbox's own package reach
// it: stand-down posts one and status counts what is held.
// The adapter registers on this file's registry, as the runtime's
// capabilities do, so standdown and app/lifecycle import no
// facts/inbox: a store is reached through its port, never imported.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// InboxMaxText is the most of one note an inbox keeps: a note is a pointer,
// not a report, and the inbox cuts what passes it. A sender that holds more
// keeps it whole elsewhere and sends a pointer, or is refused.
const InboxMaxText = 1000

// ErrNoteTooLong is a message refused for passing InboxMaxText: nothing of
// it was delivered.
var ErrNoteTooLong = errors.New("the text passes a note's limit")

// An InboxNote is a note skein posts to an agent: who it is from, and what,
// and the ticket it is about, owner/repo#123, when its sender named one.
// A line with no text delivers no note and still wakes the agent's hook.
type InboxNote struct {
	ID     string
	At     time.Time
	From   string
	Text   string
	Ticket string
}

// ContextNearWords follow an agent's name at the start of skein's note that
// the agent is near its context limit: the watch writes them, and a delivery
// puts a note that opens so before the others.
const ContextNearWords = "near its context limit"

// An Inbox is where notes wait for an agent.
type Inbox interface {
	// Post appends n to the agent's inbox under the state folder state, as an
	// act of ctx's step: refused once the step was left, and never for ctx's
	// end.
	Post(ctx context.Context, state, project, agent string, n InboxNote) error
	// Pending is how many notes wait, undelivered, for the agent, under the
	// state folder state. It is an error and never 0 when it could not be
	// read.
	Pending(state, project, agent string) (int, error)
}

// An InboxLister is an Inbox that lists the notes waiting, undelivered,
// for an agent, the quiet ones left out: what status lists. An
// error, never an empty list, where they could not be read.
type InboxLister interface {
	Waiting(state, project, agent string) ([]InboxNote, error)
}

// An InboxNudger is an Inbox that can nudge a running agent's hook to
// deliver what is held for it, delivering nothing of its own.
type InboxNudger interface {
	Nudge(ctx context.Context, state, project, agent string) error
}

var (
	inboxMu sync.Mutex
	inbox   Inbox
)

// RegisterInbox wires i as the build's inbox and returns a function that
// puts back what was wired before, for a test's cleanup. A build wires once.
func RegisterInbox(i Inbox) (restore func()) {
	inboxMu.Lock()
	defer inboxMu.Unlock()
	prev := inbox
	inbox = i
	return func() {
		inboxMu.Lock()
		defer inboxMu.Unlock()
		inbox = prev
	}
}

// WiredInbox is the inbox the build wired, or ErrNotRegistered naming it.
func WiredInbox() (Inbox, error) {
	inboxMu.Lock()
	defer inboxMu.Unlock()
	if inbox == nil {
		return nil, fmt.Errorf("the inbox: %w", ErrNotRegistered)
	}
	return inbox, nil
}
