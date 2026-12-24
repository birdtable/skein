package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// afterSetup is the app on Fleets with none listed, and the world its source
// reads once one is set up: that fleet, of one agent, where lists says so.
func afterSetup(t *testing.T, mk *fakeMaker, lists bool) (*Model, uitest.Screen, *Fleet) {
	t.Helper()
	f := &Fleet{Name: "acme", Here: true, Agents: 1, Off: 1, Read: true}
	none := pageWorld()
	none.Fleets = nil
	m := New(pageLook()).Making(mk).Reading(t.Context(), func(context.Context, bool) World {
		w := none
		if mk.applied > 0 && lists {
			w.Fleets = []Fleet{*f}
		}
		return w
	}).Showing(none)
	return m, uitest.ModelScreen(m), f
}

// Once its files are committed a new fleet's overview says it is ready and what
// was committed, and where the commit was left to the person it says no such
// thing. A fleet no reading lists yet is said on Fleets, never an empty page.
//
// What it costs when this fails: a person who left the commit is told it was
// made, and starts agents on files nobody has.
func TestANewFleetsOverviewSaysItIsReady(t *testing.T) {
	t.Parallel()
	setUp := []string{"n", "enter", "enter", "enter"}
	m, s, _ := afterSetup(t, newFleetOf(t), true)
	uitest.Run(s, 80, 24, setUp...)
	got := uitest.Run(s, 80, 24, "enter").Frame
	if has(t, got, "✓ acme is ready: builder-1. skein.toml and docs/runs/ are committed.", "▌› Start acme"); m.Screen() != ScreenFleet || strings.Contains(got, "isn't running") {
		t.Errorf("it is not acme's overview:\n%s", got)
	}

	m, s, f := afterSetup(t, newFleetOf(t), true)
	uitest.Run(s, 80, 24, setUp...)
	got = uitest.Run(s, 80, 24, "down", "enter").Frame
	if has(t, got, "✓ acme is ready: builder-1."); strings.Contains(got, "committed") {
		t.Errorf("a commit left to the person is said to be made:\n%s", got)
	}
	f.Running, f.Off = 1, 0
	w := m.world
	w.Fleets = []Fleet{*f}
	m.Update(worldMsg{world: w, once: true})
	f.Running, f.Off = 0, 1
	w.Fleets = []Fleet{*f}
	m.Update(worldMsg{world: w, once: true})
	if got = m.View(); strings.Contains(got, "is ready") {
		t.Errorf("a fleet that has run is still new:\n%s", got)
	}

	m, s, _ = afterSetup(t, newFleetOf(t), false)
	uitest.Run(s, 80, 24, setUp...)
	if got = uitest.Run(s, 80, 24, "enter").Frame; m.Screen() != ScreenFleets || !strings.Contains(got, "acme is set up in ~/Code/acme") {
		t.Errorf("a fleet not listed yet is not said on Fleets:\n%s", got)
	}
}

// A new fleet's overview is the page's 2.6.
//
// What it costs when this fails: the last step of setting a fleet up is not
// the agreed one.
func TestANewFleetsOverviewIsThePages(t *testing.T) {
	t.Parallel()
	m, _, _ := afterSetup(t, newFleetOf(t), true)
	m.Acting(&recordingHand{})
	got := pageDraws(m, "n", "enter", "enter", "enter", "enter")
	pageframe.Same(t, "2.6", got)
	uitest.Golden(t, "frame-2.6-80", got)
}

// Setting a fleet up reads the fleets once more, and that reading asks for no
// other, so the usual ones stay a single train.
func TestTheReadingAfterSetupStartsNoOther(t *testing.T) {
	t.Parallel()
	m, _, _ := afterSetup(t, newFleetOf(t), true)
	msg, ok := m.readOnce()().(worldMsg)
	if !ok || !msg.once {
		t.Fatalf("it reads %+v", msg)
	}
	if cmd := m.Update(msg); cmd != nil {
		t.Errorf("a reading between two asks for %T", cmd())
	}
}
