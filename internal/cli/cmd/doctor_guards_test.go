package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/doctor/holds"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// #2325: doctor words each guard an agent's runtime cannot hold as one line
// with its fix and that nothing is refused, and says nothing for a runtime
// that holds them all.
//
// What it costs when this fails: doctor says an agent is fine while it runs
// without a guard a person relies on, or names the gap with nothing to do.
func TestDoctorWordsEachUnheldGuardWithItsFix(t *testing.T) {
	t.Parallel()
	all, gaps := spec.Caps{}, spec.Caps{}
	for _, g := range roster.Guards() {
		all[g] = spec.CapEntry{State: spec.CapOn}
		gaps[g] = spec.CapEntry{State: spec.CapOn}
	}
	rule := holds.Rule
	gaps[spec.CapGuardClosed] = spec.CapEntry{State: spec.CapOff, Reason: "its hooks fail open"}
	if got := guardLines([]string{"builder-2"}, all, rule); len(got) != 0 {
		t.Errorf("a runtime holding every guard: %q, want none", got)
	}
	got := guardLines([]string{"builder-2"}, gaps, rule)
	if len(got) != 1 || !strings.HasPrefix(got[0], "builder-2: the runtime cannot hold "+string(spec.CapGuardClosed)+" (its hooks fail open); ") ||
		!strings.Contains(got[0], "move the agent to a runtime that declares the guard, or accept the gap in the roster") || !strings.HasSuffix(got[0], "nothing is refused here: the agent still starts without the guard") {
		t.Errorf("the finding: %q, want the agent, the guard, why, the fix and that nothing is refused", got)
	}
}
