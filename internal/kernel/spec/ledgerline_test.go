package spec

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The hold readers read a fleet's ledger as the plan wrote it: a hold
// stands from its first queue line until a start, resume, adoption or
// expiry, and a run ended cleanly when a close or park followed its start.
//
// What it costs when this fails: the view shows a started agent as queued,
// or a closed one as stopped unexpectedly, which the reconcile then resumes.
func TestTheHoldReadersReadAFleetsLedger(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC)
	lines := []LedgerLine{
		{At: at, Agent: "builder-2", Action: LedgerQueued, Reason: "cap 1 reached"},
		{At: at.Add(time.Minute), Agent: "hub", Action: LedgerStarted},
		{At: at.Add(2 * time.Minute), Agent: "builder-2", Action: LedgerQueued, Reason: "cap 1 still reached"},
		{At: at.Add(3 * time.Minute), Agent: "hub", Action: LedgerClosed},
		{At: at.Add(4 * time.Minute), Agent: "reviewer", Action: LedgerQueued},
		{At: at.Add(5 * time.Minute), Agent: "reviewer", Action: LedgerResumed},
	}
	if i, ok := LedgerHoldingAt(lines, "builder-2"); !ok || i != 2 {
		t.Errorf("builder-2's hold is at line %d (%v), want its last queue line, 2", i, ok)
	}
	if since, ok := LedgerHeldSince(lines, "builder-2"); !ok || !since.Equal(at) {
		t.Errorf("builder-2 is held since %s (%v), want its first queue line's %s", since, ok, at)
	}
	if _, ok := LedgerHoldingAt(lines, "reviewer"); ok {
		t.Error("reviewer's hold stands after its resume")
	}
	if ran, clean := LedgerEnded(lines, "hub"); ran != Yes || clean != Yes {
		t.Errorf("hub ran %v, clean %v; want a start a close followed", ran, clean)
	}
	if ran, clean := LedgerEnded(lines, "reviewer"); ran != Yes || clean != No {
		t.Errorf("reviewer ran %v, clean %v; want a run nothing closed", ran, clean)
	}
	if ran, clean := LedgerEnded(lines, "builder-2"); ran != No || clean != Unread {
		t.Errorf("builder-2 ran %v, clean %v; want never started", ran, clean)
	}
}

// appendOnly is a ledger that appends and reads no whole lines.
type appendOnly struct{}

func (appendOnly) AppendLedger(context.Context, string, LedgerEntry) error { return nil }

// A wired ledger that is no book is refused by name, never read as empty.
//
// What it costs when this fails: the view reads a fleet's ledger as holding
// nothing, and shows every agent as never started.
func TestAWiredLedgerThatIsNoBookIsRefused(t *testing.T) { //nolint:paralleltest // serial: the wired ledger is the build's one
	t.Cleanup(RegisterLedger(func(string) LedgerAppender { return appendOnly{} }))
	if _, err := WiredLedgerBook("state"); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("a ledger with no book reads %v, want ErrNotRegistered", err)
	}
}
