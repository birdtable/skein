// Package phase is the state check R4 uses: what a
// project's live state lets happen, as its [states.<name>] table writes it,
// or the [phases.<name>] it replaces. The state's name comes from the phase
// file on the remote, whose locator keeps its name; reading the file and the
// roster is the caller's, and this package is handed the state. Its answers
// are the ones internal/phase and the phase guard give today, word for
// word, so a roster moving from [phases] to [states] reads the same.
package phase

import "slices"

// Any is the word in a list that holds every role, repo or asker.
const Any = "*"

// A State is the live state and what it allows.
type State struct {
	// Name is the state the phase file names; Decision is the decision
	// the file cites for it, "" when it cites none.
	Name, Decision string
	// Known is whether the roster has a table for the state: a state with
	// none is unread, never "allow everything".
	Known bool
	// Roles are the roles and kinds that may start, Repos the repos a
	// push may reach, owner/name, each list Any for all.
	Roles, Repos []string
	// Unattended is a state that runs with nobody watching, where only
	// the agents, kinds or roles Ask names may ask a person.
	Unattended bool
	Ask        []string
}

// holds is whether list holds v, or Any; "" is held only by Any.
func holds(list []string, v string) bool {
	return slices.Contains(list, Any) || (v != "" && slices.Contains(list, v))
}

// named is the state's name with the decision it cites, for a refusal.
func (s State) named() string {
	if s.Decision == "" {
		return s.Name
	}
	return s.Name + " (" + s.Decision + ")"
}
