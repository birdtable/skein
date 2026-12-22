package contract

// What a person can do now about an agent, which the view, the morning
// report and the Orchestrator's notices each ask: here, so its packages read
// it without domain/state, which keeps these names for its callers.

import (
	"slices"
	"strings"
)

// NeedTrust is the note on an agent held at the runtime's folder-trust question.
const NeedTrust = "trust this folder"

// AtDialog is the note on an agent whose pane runs and whose Claude has no
// session yet: it waits at a dialog before its first prompt.
const AtDialog = "its pane runs and Claude has no session yet: answer the dialog in its pane"

// A Need is something a person can do now about an agent. Needs you lists
// these and nothing else: an account at its limit, a queued start, a crash
// or a state nobody could read is told where it is, never here, since no
// one can act on it from the list.
type Need string

// The needs.
const (
	NeedPermission Need = "permission prompt"
	NeedQuestion   Need = "question"
	NeedLogin      Need = "trust or login"
	// NeedStandDown is a stand-down refused for unsaved work: the
	// person saves it or says to drop it.
	NeedStandDown Need = "refused stand-down"
	// NeedNotices is the project's notices to the operator not getting
	// through: no agent's, and the person fixes the channel.
	NeedNotices Need = "notices"
	// NeedStalled is a heavy-job slot held by a run that has used no CPU
	// time for its job's stall_after: the holder or its lead decides
	// whether to end it (#396).
	NeedStalled Need = "stalled"
)

// PermissionWaits are waitingFor's values that ask for an approval
// (agent-view: "permission prompt for an approval ... sandbox request,
// worker request").
var PermissionWaits = []string{"permission prompt", "sandbox request", "worker request"} //nolint:gochecknoglobals // a table, read only

// NeedOf is what an agent in s, waiting for what waitingFor says, needs of
// a person now, and false when it needs nothing a person can do. The view
// and the morning report both ask this.
func NeedOf(s State, waitingFor string) (Need, bool) {
	if s != WaitingOnYou {
		return "", false
	}
	w := strings.ToLower(waitingFor)
	switch {
	case slices.Contains(PermissionWaits, w):
		return NeedPermission, true
	case strings.Contains(w, "trust") || strings.Contains(w, "login") || strings.Contains(w, "log in"):
		return NeedLogin, true
	}
	return NeedQuestion, true
}
