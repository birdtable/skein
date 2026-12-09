package contract

import "github.com/birdtable/skein/internal/kernel/spec"

// A Candidate is one declared agent, as a record is matched against it.
type Candidate struct {
	Agent string
	// Dir is the agent's folder: its dir, or <home>/agents/<agent>.
	Dir string
	// MintedID is the session id skein started it with (--session-id),
	// where a launcher's handle keeps one.
	MintedID string
	// Binding is what its SessionStart hook wrote, nil where there is none.
	Binding *spec.Binding
}
