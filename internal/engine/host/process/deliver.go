package process

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/engine/host/deliver"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hosted is the engine's fleets with the Host's delivery of a message
// (door.Deliverer): the keeper the door is handed where the engine knows
// its machine and the agents' inboxes. Every other call is the Fleets'.
type hosted struct {
	*Fleets
	release string
	machine string
	state   string
	inbox   func(held spec.InboxRows) spec.Inbox
	now     func() time.Time
}

var _ door.Deliverer = hosted{}

// Release is the release version the Engine was built as, which the door's
// answers carry.
func (h hosted) Release() string { return h.release }

// released is the Fleets, with the release the Engine was built as for the
// door's answers to carry.
type released struct {
	*Fleets
	release string
}

// Release is the release version the Engine was built as.
func (r released) Release() string { return r.release }

// Deliver is door.Deliverer's: m, for an agent of the owned fleet project,
// delivered on this machine by the Host (engine/host/deliver), its row and
// any retry written through the fleet's one writer, and a message for an
// agent on another machine held in the fleet's outbox until the link is back.
func (h hosted) Deliver(ctx context.Context, project string, m spec.HostMessage) (spec.HostMessage, error) {
	db, err := h.Rows(project)
	if err != nil {
		return m, err
	}
	rows, ok := db.(interface {
		hostRows
		spec.HostMessages
	})
	if !ok {
		return m, fmt.Errorf("%s's database keeps no messages or Host's timers, so it takes no message", project)
	}
	held, _ := db.(spec.InboxRows) //nolint:errcheck // a database with no inbox: its notes are refused by the inbox, by name
	out, _ := db.(spec.Outbox)     //nolint:errcheck // a database with no outbox refuses another machine's message: spec.ErrNoOutbox
	d := deliver.Deliverer{Project: project, Machine: h.machine, State: h.state, Inbox: h.inbox(held), Messages: rows, Timers: rows, Outbox: out, Now: h.now,
		Agents: func(ctx context.Context) ([]spec.AgentState, error) { return rows.AgentStates(ctx, project) }}
	return d.Deliver(ctx, m)
}

// hostsHere is whether c hands the Host what it needs on this machine: its
// name, the agents' inboxes and the databases its rows are in.
func hostsHere(c Config) bool { return c.Databases != nil && c.Machine != "" && c.Inbox != nil }

// keeper is what the door is handed: fl, with the Host's delivery where c
// hands it what it needs.
func keeper(c Config, fl *Fleets, now func() time.Time) door.Keeper {
	if !hostsHere(c) {
		return released{Fleets: fl, release: c.Release}
	}
	return hosted{Fleets: fl, release: c.Release, machine: c.Machine, state: c.State, inbox: c.Inbox, now: now}
}
