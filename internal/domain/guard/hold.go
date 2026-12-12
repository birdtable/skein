package guard

// A push hold, as the gate matches it: the phase file names it (phase.Hold),
// the hook hands it in, and a gated line inside its scope is refused at the
// push, with who holds it, until what and why, whatever the phase lets
// through. It fails closed: a push whose repo or branch can't be read is
// inside every hold that names one.

import (
	"fmt"
	"path"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
)

// A Hold is one push hold: its id, its scope (the project or a repo), the
// pattern of the branches it holds ("" for any), and who holds it, until
// what, and why.
type Hold struct {
	ID, Scope, Branch, Owner, Until, Reason string
}

// HeldBy is the first of the phase's holds a gated line in is inside.
func (in GateInput) HeldBy() (Hold, bool) {
	for _, h := range in.Phase.Holds {
		if in.inScope(h) && in.onBranch(h) {
			return h, true
		}
	}
	return Hold{}, false
}

// inScope is whether h's scope takes in: every line of h's project, and a
// line to h's repo, or to a repo that could not be read.
func (in GateInput) inScope(h Hold) bool {
	switch repo := in.Repo(); {
	case h.Scope == in.Project && in.Project != "":
		return true
	case !strings.Contains(h.Scope, "/"):
		return false
	case repo == "":
		return true
	default:
		return strings.EqualFold(h.Scope, repo)
	}
}

// onBranch is whether in reaches a branch h holds: any, where h names
// none; one its pattern matches, or one that could not be read, otherwise.
func (in GateInput) onBranch(h Hold) bool {
	if h.Branch == "" || in.BranchesUnread {
		return true
	}
	for _, b := range in.Branches {
		if ok, err := path.Match(h.Branch, b); ok || err != nil {
			return true
		}
	}
	return false
}

// refuses is the gate's refusal of a gated line to repo, by h.
func (h Hold) refuses(repo string) Decision {
	what := h.Scope
	if h.Branch != "" {
		what += " (branches " + h.Branch + ")"
	}
	return Decision{Deny: true, Held: true, Hold: h.ID, Reason: fmt.Sprintf(
		"skein gate: pushes to %s are held by %s until %s: %s (hold %s). This command, to %s, is refused and nothing ran. Don't retry it, and don't ask when the hold lifts: skein wakes you once it leaves the phase file, and %s lists the holds.",
		what, h.Owner, h.Until, h.Reason, h.ID, orUnread(repo), names.Expand(names.Tool+" {hold}"))}
}
