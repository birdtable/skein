package spec

import (
	"fmt"
	"sync"
)

var (
	ledgerMu sync.Mutex                        //nolint:gochecknoglobals // the build's one wiring seam, as WiredEvents's; cmd/skein's init fills it
	ledgerAt func(state string) LedgerAppender //nolint:gochecknoglobals // the build's one wiring seam, as WiredEvents's; cmd/skein's init fills it
)

// RegisterLedger wires at as the build's ledger, the one under a state
// folder, and returns a function that puts back what was wired before, for
// a test's cleanup. The Orchestrator's code appends through it and imports
// no facts/ledger.
func RegisterLedger(at func(state string) LedgerAppender) (restore func()) {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	prev := ledgerAt
	ledgerAt = at
	return func() {
		ledgerMu.Lock()
		defer ledgerMu.Unlock()
		ledgerAt = prev
	}
}

// WiredLedger is the ledger under the state folder state that the build
// wired, or ErrNotRegistered naming it.
func WiredLedger(state string) (LedgerAppender, error) {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	if ledgerAt == nil {
		return nil, fmt.Errorf("the ledger: %w", ErrNotRegistered)
	}
	return ledgerAt(state), nil
}
