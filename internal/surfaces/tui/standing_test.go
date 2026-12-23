package tui

import (
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A fleet's count line says every state it has agents in, and one row those that
// don't run: who fell by name, or how many, and the rest. A queued agent that
// needs a person is under Needs you.
//
// What it costs when this fails: a crashed agent reads as one that is off.
func TestTheOverviewSaysWhoDoesNotRun(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	for i := range w.Fleets {
		if w.Fleets[i].Name == "acme" {
			w.Fleets[i].Here, w.Fleets[i].Keeps = true, KeepsYes
			w.Fleets[i].Queued, w.Fleets[i].Off, w.Fleets[i].Down, w.Fleets[i].Blocked = 10, 11, 1, 1
		}
	}
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(w)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
	uitest.Golden(t, "states-80", f)
	has(t, f, "6 running (2 need you) · 10 queued · 11 off · 1 down", needsHead, "Not running 22 …   1 down · the rest wait or are off")
	w.Engine = EngineDown
	has(t, uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 80, 24).Frame, "Queued agents wait for the Engine: start it.")
	for want, f := range map[string]Fleet{
		"web down · the rest wait or are off": {Queued: 1, Off: 1, Down: 1, DownNames: []string{"web"}},
		"web and ops down · the rest are off": {Off: 1, Down: 2, DownNames: []string{"web", "ops"}},
		"3 down · the rest wait":              {Queued: 1, Down: 3, DownNames: []string{"web", "ops", "e2e"}},
		"1 down":                              {Down: 1},
		"3 queued · 23 off":                   {Queued: 3, Off: 23},
		"2 off":                               {Off: 2},
	} {
		if got := f.othersSay(); got != want {
			t.Errorf("%+v says %q, not %q", f, got, want)
		}
	}
}
