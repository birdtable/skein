package cmd

import (
	"fmt"
	"testing"
	"time"
)

// A crew reads its time from the func its command was handed when the crew is
// opened (#3534). The guards, every plan, a folder's decision, the watch and a
// park read fl.now, so a test that swaps fleetNow reaches each of them
// through here. TestGoldenJSONForms's documents carry no time, so it goes green
// whatever clock reaches them: this is the check that the swap still reaches them.
//
// What it costs when this fails: a crew reads the machine's clock under a test
// that fixed one, and a plan's or a guard's time is the run's, not the test's.
func TestACrewReadsTheClockItsCommandWasHanded(t *testing.T) { //nolint:paralleltest // serial: it swaps fleetNow, the package's own
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	at := time.Date(2026, 10, 21, 7, 30, 0, 0, time.UTC)
	swap(t, &fleetNow, func() time.Time { return at })
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	if got := fl.now(); !got.Equal(at) {
		t.Errorf("the crew reads %v, want the swapped func's %v", got, at)
	}
}
