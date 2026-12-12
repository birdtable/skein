package phase

// A push hold is a scoped entry of the phase file: pushes to a repo, or of
// the whole project, held by an owner until a condition, for a reason. The
// gate refuses a push inside one at the push itself, naming all three, so
// an agent learns of a hold when it pushes and is never woken to be told
// of it; the hold leaves when its entry leaves the file, and the next
// round of the Engine's worker wakes each agent it refused.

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
// each is whole (CheckHold) and no id is named twice.
func checkHolds(holds []Hold) error {
	seen := map[string]bool{}
	for i, h := range holds {
		if err := CheckHold(h); err != nil {
			return fmt.Errorf("the phase file's hold %d: %w", i+1, err)
		}
		if seen[h.ID] {
			return fmt.Errorf("the phase file names hold %s twice", h.ID)
		}
		seen[h.ID] = true
	}
	return nil
}

// CheckHold is why h is no hold, nil where it names its id, scope, owner,
// condition and reason, and its branch, if any, is a pattern.
func CheckHold(h Hold) error {
	var missing []string
	for _, f := range []struct{ key, v string }{{"id", h.ID}, {"scope", h.Scope}, {"owner", h.Owner}, {"until", h.Until}, {"reason", h.Reason}} {
		if strings.TrimSpace(f.v) == "" {
			missing = append(missing, f.key)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the hold has no %s", strings.Join(missing, ", "))
	}
	if _, err := path.Match(h.Branch, ""); h.Branch != "" && err != nil {
		return fmt.Errorf("hold %s has branch %q, which is no pattern: %w", h.ID, h.Branch, err)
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
