package ledger

// The line for a machine probe's run that says something.

import "time"

// ProbeLine is machine's line, with no place on its chain yet, that says
// action of a probe of project's at at, and why: spec.LedgerProbeFailed or
// spec.LedgerProbeUnread.
func ProbeLine(machine, project, action string, at time.Time, reason string) ([]byte, error) {
	return engineLine(machine, project, at, action, reason)
}
