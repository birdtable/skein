package cmd

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// The app takes each fleet's keeping state from the Engine's answer: kept,
// stopped with how many times it ended, a fleet the Engine was never handed,
// and a state this skein doesn't know, which is unread (R5).
//
// What it costs when this fails: queued agents that nothing starts are said to
// start by themselves, and the person waits.
func TestTheAppReadsWhetherAFleetsQueuedAgentsStart(t *testing.T) {
	t.Parallel()
	w := &tui.World{Fleets: []tui.Fleet{{Name: "acme"}, {Name: "tidy"}, {Name: "beta"}, {Name: "gamma"}}}
	keepsOf(w, []spec.Keeping{{Fleet: "tidy", State: spec.KeepingKept, Ends: 2}, {Fleet: "acme", State: spec.KeepingHeld, Ends: 5}, {Fleet: "gamma", State: "new"}})
	for i, want := range []tui.Fleet{{Keeps: tui.KeepsStopped, Ends: 5}, {Keeps: tui.KeepsYes}, {Keeps: tui.KeepsNot}, {Keeps: tui.KeepsUnread}} {
		if f := w.Fleets[i]; f.Keeps != want.Keeps || f.Ends != want.Ends {
			t.Errorf("%s is read as %v after %d ends, want %v after %d", f.Name, f.Keeps, f.Ends, want.Keeps, want.Ends)
		}
	}
}
