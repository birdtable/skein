package main

// The ledger checks each line's kind against skein's words before Append
// writes it. facts/ledger sits below domain and cannot import domain/words,
// so the entry hands it the check, at init, which the hook's run of this
// binary reaches too. It wires the ledger's Book the same way,
// skein-engine's, reached over its socket (wire_engineclient.go), and is the
// build's spec.LedgerAppender, which the Orchestrator's code appends
// through.

import (
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

func init() { //nolint:gochecknoinits // wires the ledger's kind check and book, one file per adapter's wiring
	ledger.KindOK = words.KindOK
	ledger.Use(&ledger.Engine{
		Records: ledgerRecords,
		Reads:   ledgerReads,
		Machine: event.LocalMachine,
		Lost:    func(line string) { ui.Warn("%s", line) },
	})
	ledger.Register()
}
