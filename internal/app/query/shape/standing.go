package api //nolint:revive,nolintlint // the contract's package, named before this file; revive names it on one file of the package, and which one moves with GOOS

import (
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
)

// Standing is where an agent stands for a start, read from its state word.
type Standing int

// The standings. Unread is the zero value: a state word that is unknown, or
// one this build does not know, is never off (R5).
const (
	StandingUnread  Standing = iota
	StandingRunning          // working, idle, waiting on you, starting or standing down
	StandingDown             // stopped unexpectedly
	StandingOff              // exited, done or never started
	StandingHeld             // a person's stop holds it down
	StandingQueued           // a guard or its lead holds its start back
)

// Standing is where a stands for a start.
func (a Agent) Standing() Standing {
	switch s := contract.State(a.State); {
	case s.Running():
		return StandingRunning
	case s == contract.StoppedUnexpectedly:
		return StandingDown
	case s == contract.Exited, s == contract.Done, s == contract.NotStarted:
		return StandingOff
	case s == contract.Held:
		return StandingHeld
	case s == contract.Queued:
		return StandingQueued
	}
	return StandingUnread
}

// Lead is who a reports to, "" where it reports to the operator.
func (a Agent) Lead() string {
	if a.ReportsTo == roster.Operator {
		return ""
	}
	return a.ReportsTo
}
