package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A fleet's count line says every state it has agents in, and its overview
// lists those that don't run once each, by state, with what to do. A queued
// agent that needs a person is under Needs you alone.
//
// What it costs when this fails: a person can't tell a crashed agent from one
// that starts by itself, or chases one that waits on nobody.
func TestTheOverviewSaysWhatToDoAboutEachState(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	for i := range w.Fleets {
		if w.Fleets[i].Name == "acme" {
			w.Fleets[i].Here, w.Fleets[i].Keeps = true, KeepsYes
			w.Fleets[i].Queued, w.Fleets[i].Off, w.Fleets[i].Down, w.Fleets[i].Blocked = 10, 11, 1, 1
		}
	}
	draw := func(w World) string {
		return uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 80, 24).Frame
	}
	f := draw(w)
	uitest.Golden(t, "states-80", f)
	if !strings.Contains(f, "6 running (2 need you) · 10 queued · 11 off · 1 down") {
		t.Errorf("the count line does not say each state:\n%s", f)
	}
	want := "1 down start it again\n9 queued start by themselves, nothing for you to do\n11 off start only when you ask"
	if got := rowsUnder(f, "Not running", 3); got != want {
		t.Errorf("the agents that don't run are\n%s\nnot\n%s", got, want)
	}
	w.Engine = EngineDown
	if f := draw(w); !strings.Contains(f, "9 queued   wait for the Engine: start it") {
		t.Errorf("with the Engine down the queued agents are said to start by themselves:\n%s", f)
	}
}
