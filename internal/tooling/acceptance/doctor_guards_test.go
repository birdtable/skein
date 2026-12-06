package acceptance

import (
	"strings"
	"testing"
)

// #2325, through the binary: doctor with a roster whose agents run Claude, which
// holds every guard, says no guard is missing and ends as it did. A runtime
// that cannot hold one is the unit test's (cmd, TestDoctorWordsEachUnheldGuardWithItsFix),
// since no second runtime is built.
//
// What it costs when this fails: doctor warns of a guard Claude holds, and a
// person chases a gap that is not there.
func TestDoctorSaysNoGuardIsMissingWhereTheRuntimeHoldsThemAll(t *testing.T) {
	t.Parallel()
	_, _, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("doctor")
	if strings.Contains(r.Out(), "the runtime cannot hold") || strings.Contains(r.Out(), "the guards: not read") {
		t.Errorf("doctor names a guard Claude holds:\n%s", r.Out())
	}
}
