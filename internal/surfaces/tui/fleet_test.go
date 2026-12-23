package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// tabsLine is a frame's tab bar.
func tabsLine(frame string) string { return strings.Split(frame, "\n")[1] }

// skein in a fleet's folder opens that fleet's overview, its tab lit; anywhere
// else it opens Fleets.
//
// What it costs when this fails: a person in their fleet's folder has to find
// it in a list first, or acts on a fleet they never saw named.
func TestAFleetsFolderOpensItsOverview(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	w.Fleets[1].Dir = "~/src/acme"
	frame := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 80, 24).Frame
	uitest.Golden(t, "overview-80", frame)
	lines := strings.Split(frame, "\n")
	if want := "  Fleets  ╎ [acme] (2 need you)  shop (1 needs you)   tidy   docs"; tabsLine(frame) != want {
		t.Errorf("the tabs are %q, not %q, acme's lit", tabsLine(frame), want)
	}
	if !strings.HasPrefix(lines[2], "╭─ acme ─") || !strings.Contains(lines[2], "6 running (2 need you)") {
		t.Errorf("the panel is not acme's, with what runs on its edge: %q", lines[2])
	}
	if got, want := rowsUnder(frame, "Needs you", 2), "hub 31 min waiting on a permission prompt\nbuilder-2 its tests job has stalled"; got != want || !strings.Contains(frame, "~/src/acme") {
		t.Errorf("the overview does not say who in acme needs you, oldest first, and where it is:\n%s", frame)
	}
	if f := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 80, 24, "down").Frame; !strings.Contains(frame, "▌› hub") || !strings.Contains(f, "▌› builder-2") {
		t.Errorf("the oldest need is not selected, or down does not move to the next:\n%s", f)
	}
	foot := lines[len(lines)-1]
	if !strings.Contains(foot, "esc  fleets") || !strings.Contains(foot, "/  find") || strings.Contains(foot, "↵") || !strings.HasSuffix(foot, "$ skein fleet show --fleet acme") {
		t.Errorf("the key bar is %q, not esc, / and acme's command, with no ↵ while no row acts", foot)
	}

	// at 80 the movement keys give way to the rest, whole; with room they show
	wide := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 110, 24).Frame
	if !strings.Contains(wide, "esc  fleets   ←→  fleet   ↑↓  move   /  find   q  quit   ?  help") {
		t.Errorf("at 110 the key bar lacks a key of the overview:\n%s", wide)
	}

	w.Fleets[1].Here = false
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(w)
	if m.Screen() != ScreenFleets {
		t.Errorf("with no fleet here the app opened on %q, not Fleets", m.Fleet())
	}
}

// ← and → move between the tabs, held at either end, and Fleets is the first;
// esc on a fleet goes back to Fleets with that fleet selected, and ↵ on a row
// opens its fleet, even one folded into +N, whose tab then shows. The quiet
// fleets come after the busy ones, as many as fit.
//
// What it costs when this fails: a person can't get from one fleet to the
// next, or lands on Fleets with their place lost.
func TestTabsMoveBetweenFleets(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(fourFleets())
	s := uitest.ModelScreen(m)
	for _, c := range []struct {
		key, fleet string
	}{
		{"right", "shop"}, {"right", "tidy"}, {"right", "docs"}, {"right", "docs"}, {"left", "tidy"}, {"left", "shop"}, {"left", "acme"}, {"left", ""}, {"left", ""}, {"l", "acme"}, {"h", ""},
	} {
		uitest.Run(s, 80, 24, c.key)
		if m.Fleet() != c.fleet {
			t.Errorf("after %s the app is on %q, not %q", c.key, m.Fleet(), c.fleet)
		}
	}
	uitest.Run(s, 80, 24, "right", "right", "esc")
	if f := uitest.Run(s, 80, 24).Frame; m.Screen() != ScreenFleets || !strings.Contains(f, "▌› shop") {
		t.Errorf("esc on shop did not go back to Fleets with shop selected:\n%s", f)
	}
	narrow := fourFleets()
	narrow.Fleets[3].Name = "a-fleet-whose-name-takes-the-room"
	if f := uitest.Run(uitest.ModelScreen(fleetsModel(narrow)), 62, 24).Frame; tabsLine(f) != " [Fleets] ╎  acme   shop   tidy  +1 more" {
		t.Errorf("at 62 the tabs are %q, not the fleets that fit and the rest counted", tabsLine(f))
	}
	fold := fleetsModel(narrow)
	fs := uitest.ModelScreen(fold)
	uitest.Golden(t, "folded-62", uitest.Run(fs, 62, 24, "right", "right", "right").Frame)
	if fold.Fleet() != "tidy" {
		t.Errorf("the last tab before +1 more is %q, not tidy", fold.Fleet())
	}
	if f := uitest.Run(fs, 62, 24, "right").Frame; fold.Screen() != ScreenFleets || !strings.Contains(f, narrow.Fleets[3].Name) {
		t.Errorf("right onto +1 more did not open Fleets, which lists the folded fleet:\n%s", f)
	}
	f := uitest.Run(s, 80, 24, "down", "down", "enter").Frame
	if m.Fleet() != "docs" || !strings.Contains(tabsLine(f), "[docs]") || !strings.Contains(f, "Its one agent isn't running.") {
		t.Errorf("enter on docs, a quiet fleet, did not open it with its tab lit:\n%s", f)
	}
}

// A fleet's overview offers only the actions that do something: the whole
// fleet's Start where nothing runs, and its Stop on none until it is built. A fleet with an
// agent down says so on its count line, never folded into nothing.
//
// What it costs when this fails: a person presses ↵ on a row that does
// nothing, or a crashed agent reads as off.
func TestTheOverviewOffersItsActions(t *testing.T) {
	t.Parallel()
	w := fourFleets()
	w.Fleets[0].Down = 1
	m := New(widgets.Look{Plain: true}).Showing(w)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24, "down", "down", "enter").Frame
	if !strings.Contains(f, "▌› Start tidy") || strings.Contains(f, "Stop tidy") || !strings.Contains(f, "nothing running · 1 down") {
		t.Errorf("tidy's overview doesn't open on its start, offers a stub, or does not count its agent down:\n%s", f)
	}
	f = uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(fourFleets())), 80, 24).Frame
	if strings.Contains(f, "Start acme") || strings.Contains(f, "Stop acme") {
		t.Errorf("acme, running, offers a stub:\n%s", f)
	}
	if !strings.Contains(f, "▌› Start one agent …") || !strings.Contains(f, "↵  start …") {
		t.Errorf("the key bar does not give ↵ the selected row's verb:\n%s", f)
	}
}
