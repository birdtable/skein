package roster

// What a launcher needs of the machine, one finding per missing access, each
// with its fix (G-609, #576). The finding is domain/words' one text (G-603),
// so doctor, the plan and a refused start say the same line.

import (
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/domain/words/contract"
	"github.com/birdtable/skein/internal/kernel/access"
)

// The accesses a launcher needs, by the word its finding leads with.
const (
	Reach    = "reach"    // the launcher answers at the address machine.toml gives
	Caller   = "caller"   // the launcher names this device as a caller
	MayRun   = "may run"  // the caller may run another session
	Accounts = "accounts" // the runtime's login the agent can run under
	Repo     = access.Git // A-1: the machine's git login reaches the roster's repo
	Trust    = "trust"    // the runtime trusts the agent's folder
)

// Accesses is every access a start checks, in the order doctor prints them.
func Accesses() []string { return []string{Reach, Caller, MayRun, Accounts, Repo, Trust} }

// fix is check's fix, in words: what skein does itself, or whose it is when
// skein can't, never a step for a person to type; "" for a check that is not
// one of Accesses.
func fix(check string) string {
	switch check {
	case Reach:
		return "skein reads it again on the next round; the launcher is its owner's to start"
	case Caller:
		return "a grant for this device, which the launcher's owner gives"
	case MayRun:
		return "the start waits until one of the caller's sessions ends"
	case Accounts:
		return "a person's login on this machine; skein signs nobody in (R6)"
	case Repo:
		return "the machine's git login for the repo, which is a person's"
	case Trust:
		return "skein trusts the folder itself as it starts the agent"
	}
	return ""
}

// An AccessFinding is a missing access, in words' one text, with its fix.
type AccessFinding struct {
	contract.Finding
}

// Text is the finding's line and its fix: what doctor and the plan print.
func (f AccessFinding) Text() string { return f.Line() + "; fix: " + f.Fix }

// Refusal is the line a start that f blocks is refused with: the finding's own
// text, never a second wording.
func Refusal(f AccessFinding) string { return f.Text() }

// FindingOf is a's finding as the access check, and false when a is usable
// or check is not one of Accesses. An unread reading is a finding, as words.Of
// has it.
func FindingOf(check string, a access.Access) (AccessFinding, bool) {
	text := fix(check)
	if text == "" {
		return AccessFinding{}, false
	}
	a.Check = check
	f, ok := words.Of(a)
	if !ok {
		return AccessFinding{}, false
	}
	f.Fix = text
	return AccessFinding{Finding: f}, true
}
