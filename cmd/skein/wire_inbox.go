package main

// The inbox standdown and app/lifecycle reach through spec.Inbox (D24).

import "github.com/birdtable/skein/internal/facts/inbox"

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	inbox.Register()
}
