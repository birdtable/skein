package main

// The inbox standdown and app/lifecycle reach through spec.Inbox (D24), and
// where an agent's notes wait: its fleet's inbox table, which skein-engine
// keeps, reached over its socket (inboxRows, wire_engineclient.go). On disk
// only each agent's wake file is kept, which its hook watches.

import (
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	inbox.Use(inbox.Rows{Open: inboxRows, Machine: spool.LocalMachine, Now: time.Now})
	inbox.Register()
}
