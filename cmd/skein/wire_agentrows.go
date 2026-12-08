package main

// The name a fleet worker's rows go under, and status reads held starts by:
// this machine's, as its ledger chain and skein-engine have it.

import (
	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/facts/spool"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	agentrows.LocalMachine = spool.LocalMachine
}
