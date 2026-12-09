package observe

// The hook events' readings beside the session records: which session a
// record names, and an agent's past moment (hookrows.go reads them).

import (
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HookOf is the reading of rds' one session in hooks, nil where there is
// not exactly one or hooks holds none for it.
func HookOf(hooks map[string]*contract.HookReading, rds []spec.SessionRead) *contract.HookReading {
	if len(rds) != 1 || rds[0].Err != nil {
		return nil
	}
	return hooks[rds[0].Record.SessionID]
}

// An AtQuery asks for a project's Agents as they were At, reading the
// hook events from From on.
type AtQuery struct {
	Project  string
	Agents   []string
	From, At time.Time
}

// SessionsOf is every session id the records found for a roster's agents
// hold, the sessions Hooks is asked about.
func SessionsOf(found map[string][]spec.SessionRead) []string {
	var out []string
	for _, rds := range found {
		for _, rd := range rds {
			if rd.Err == nil && rd.Record.SessionID != "" {
				out = append(out, rd.Record.SessionID)
			}
		}
	}
	return out
}
