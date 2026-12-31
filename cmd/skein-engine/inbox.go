package main

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// useInbox wires the inbox the hook's answers reach in this process, as the
// skein program wires its own: a SendMessage the Engine holds for an agent
// that does not run waits in its fleet's inbox table, read and written through
// the fleet's one writer in rows, never in an inbox file that nothing reads.
func useInbox(rows *ownRows, state, machine string) {
	inbox.Use(answersInbox(rows, state, machine))
}

// answersInbox is the inbox of the hook's answers: a hook's, so a note
// waits within the hook's budget (R9), never a command's write wait. Another
// state folder's inbox is another Engine's, reached over its socket.
func answersInbox(rows *ownRows, state, machine string) inbox.Rows {
	open := func(at, _ string) (spec.InboxRows, error) {
		if at == state {
			return &ownInbox{rows: rows, waits: engineclient.AtSocket(at)}, nil
		}
		return engineclient.AtSocket(at), nil
	}
	return inbox.Rows{Open: open, Machine: func() string { return machine }, Now: time.Now, Hook: true}
}

// hostInbox is the Host's inbox for machine over a fleet's own inbox table,
// held: the notes its deliverer puts into an agent's inbox wait there, read
// and written through the fleet's one writer in this process, never over
// the Engine's own socket, and the agent's wake file moves so its hook
// fires. A fleet whose database keeps no inbox refuses a note, by name.
func hostInbox(machine string) func(held spec.InboxRows) spec.Inbox {
	return func(held spec.InboxRows) spec.Inbox {
		open := func(_, project string) (spec.InboxRows, error) {
			if held == nil {
				return nil, fmt.Errorf("%s's database keeps no inbox, so a note for it has nowhere to wait", project)
			}
			return held, nil
		}
		return inbox.Port{Store: inbox.Rows{Open: open, Machine: func() string { return machine }, Now: time.Now}}
	}
}
