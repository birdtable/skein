package ledger

// The line for a machine probe's run that says something.

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ProbeLine is the line after head on machine's chain that says action of a
// probe of project's at at, and why: spec.LedgerProbeFailed or
// spec.LedgerProbeUnread.
func ProbeLine(head spec.Head, machine, project, action string, at time.Time, reason string) ([]byte, error) {
	return Next(head, Line{Machine: machine, At: at.UTC(), Project: project, Action: action, By: "engine", Reason: reason})
}
