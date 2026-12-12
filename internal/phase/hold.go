package phase

// A push hold is a scoped entry of the phase file: pushes to a repo, or of
// the whole project, held by an owner until a condition, for a reason. The
// gate refuses a push inside one at the push itself, naming all three, so
// an agent learns of a hold when it pushes and is never woken to be told
// of it; the hold leaves when its entry leaves the file, and the watch's
// next round wakes each agent it refused.

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// A Hold is one push hold: ID names it, Scope is the project or a repo
// (owner/name), Branch, when set, a pattern the push's branch matches (as
// path.Match reads one), and Owner, Until and Reason who holds it, until
// what, and why. Since is when it began, as its writer wrote it.
type Hold struct {
	ID     string `json:"id"`
	Scope  string `json:"scope"`
	Branch string `json:"branch,omitempty"`
	Owner  string `json:"owner"`
	Until  string `json:"until"`
	Reason string `json:"reason"`
	Since  string `json:"since,omitempty"`
}

// checkHolds is why holds can't be read as the file's holds, nil where
// each names its id, scope, owner, condition and reason, no id twice, and
// each branch is a pattern.
func checkHolds(holds []Hold) error {
	seen := map[string]bool{}
	for i, h := range holds {
		missing := []string{}
		for _, f := range []struct{ key, v string }{{"id", h.ID}, {"scope", h.Scope}, {"owner", h.Owner}, {"until", h.Until}, {"reason", h.Reason}} {
			if strings.TrimSpace(f.v) == "" {
				missing = append(missing, f.key)
			}
		}
		switch {
		case len(missing) > 0:
			return fmt.Errorf("the phase file's hold %d has no %s", i+1, strings.Join(missing, ", "))
		case seen[h.ID]:
			return fmt.Errorf("the phase file names hold %s twice", h.ID)
		}
		if _, err := path.Match(h.Branch, ""); h.Branch != "" && err != nil {
			return fmt.Errorf("the phase file's hold %s has branch %q, which is no pattern: %w", h.ID, h.Branch, err)
		}
		seen[h.ID] = true
	}
	return nil
}

// Entry is h as the phase file holds it, one JSON object.
func (h Hold) Entry() string {
	b, _ := json.Marshal(h) //nolint:errcheck // strings only: it always marshals
	return string(b)
}

// Line is h as a list says it: its id, what it holds, who, until what and why.
func (h Hold) Line() string {
	what := "pushes to " + h.Scope
	if h.Branch != "" {
		what += " on branches " + h.Branch
	}
	s := h.ID + ": " + what + ", held by " + h.Owner + " until " + h.Until
	if h.Since != "" {
		s += " (since " + h.Since + ")"
	}
	return s + ": " + h.Reason
}
