package main

// The inbox standdown and app/lifecycle reach through spec.Inbox (D24), and
// where an agent's notes wait: its fleet's inbox table, which skein-engine
// keeps, reached over its socket. On disk only each agent's wake file is
// kept, which its hook watches.

import (
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	inbox.Use(inbox.Rows{Open: inboxRows, Machine: spool.LocalMachine, Now: time.Now})
	inbox.Register()
}

// inboxRows is the fleets' inbox tables, through skein-engine's socket for
// the state folder state, each note held, handed or dropped recorded, and
// each read that fails.
func inboxRows(state, _ string) (spec.InboxRows, error) {
	return edges.WrapInboxRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
}
