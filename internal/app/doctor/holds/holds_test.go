package holds

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Rule hands the roster's finding over whole: the guard a runtime declares
// off, and the reason it gave.
//
// What it costs when this fails: doctor names the wrong guard, or none, for
// an agent whose runtime cannot hold one.
func TestRuleCarriesTheRostersFinding(t *testing.T) {
	t.Parallel()
	caps := spec.Caps{spec.CapGuardClosed: {State: spec.CapOff, Reason: "its hooks fail open"}}
	for _, u := range Rule(caps, nil) {
		if u.Guard == spec.CapGuardClosed {
			if u.Reason != "its hooks fail open" {
				t.Errorf("the closed guard's reason is %q, want the runtime's own", u.Reason)
			}
			return
		}
	}
	t.Error("the closed guard declared off is not among the unheld")
}
