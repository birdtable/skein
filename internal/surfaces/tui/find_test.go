package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// findFleets is fourFleets with each fleet's agents named, builders across
// two fleets so one name is found in both.
func findFleets() World {
	w := fourFleets()
	names := map[string][]string{
		"tidy": {"hub", "builder-1"},
		"acme": {"hub", "builder-1", "builder-2", "Reviewer"},
		"shop": {"checkout-fixer"},
		"docs": {},
	}
	for i := range w.Fleets {
		w.Fleets[i].Names = names[w.Fleets[i].Name]
	}
	return w
}

// "/" on the Fleets screen opens a filter over every fleet's agents: each
// letter narrows it, case aside, every fleet is searched, a row names its
// agent and its fleet, and the key bar's command follows the row. Enter opens
// the overview of the agent's fleet and esc closes the filter with nothing
// opened, back where it was opened: Fleets or an overview. ctrl+c quits from
// it as from any screen. The letters j and k are text here, not movement.
//
// What it costs when this fails: finding an agent means knowing its fleet
// first, and typing a name in a fleet with 28 agents moves the selection
// instead.
func TestFindFiltersEveryFleetsAgents(t *testing.T) {
	t.Parallel()
	open := func(keys ...string) (*Model, string) {
		m := fleetsModel(findFleets())
		return m, uitest.Run(uitest.ModelScreen(m), 80, 24, keys...).Frame
	}
	_, all := open("/")
	uitest.Golden(t, "find-80", all)
	for _, want := range []string{"╭─ Find ─", "/ ▏", "hub", "Reviewer", "checkout-fixer", "esc  back", "↵  open"} {
		if !strings.Contains(all, want) {
			t.Errorf("an empty filter lacks %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "/  find") {
		t.Errorf("the filter's key bar offers the key that opened it:\n%s", all)
	}

	_, built := open("/", "B", "u", "i")
	rows := strings.Join(strings.Fields(built), " ")
	for _, want := range []string{"builder-1 tidy", "builder-1 acme", "builder-2 acme", "/ Bui▏", "$ skein fleet show --fleet acme"} {
		if !strings.Contains(rows, want) {
			t.Errorf("the filter for Bui lacks %q:\n%s", want, built)
		}
	}
	for _, not := range []string{"hub", "checkout-fixer", "Reviewer"} {
		if strings.Contains(built, not) {
			t.Errorf("the filter for Bui still shows %q:\n%s", not, built)
		}
	}

	_, none := open("/", "z", "z")
	if !strings.Contains(none, "no agent is named like zz") {
		t.Errorf("a filter with no hit does not say so:\n%s", none)
	}

	m, down := open("/", "b", "u", "i", "down", "enter")
	if h, ok := m.Opened(); !ok || h != (Hit{Fleet: "acme", Agent: "builder-2"}) {
		t.Errorf("enter on the second hit opened %+v, %v, not builder-2 of acme:\n%s", h, ok, down)
	}
	if m.Fleet() != "acme" || strings.Contains(down, "╭─ Find") {
		t.Errorf("enter did not leave the filter for acme's overview:\n%s", down)
	}

	m, esc := open("/", "h", "esc")
	if _, ok := m.Opened(); ok || strings.Contains(esc, "╭─ Find") {
		t.Errorf("esc opened an agent or kept the filter:\n%s", esc)
	}
	m, _ = open("/", "z", "enter")
	if _, ok := m.Opened(); ok {
		t.Error("enter with no hit opened an agent")
	}

	m, esc = open("right", "/", "h", "esc")
	if m.Fleet() != "acme" || strings.Contains(esc, "╭─ Find") {
		t.Errorf("esc from a filter opened on acme's overview went to %q:\n%s", m.Fleet(), esc)
	}
	if m, shop := open("right", "/", "c", "h", "e", "enter"); m.Fleet() != "shop" {
		t.Errorf("enter from acme's overview opened %q, not shop:\n%s", m.Fleet(), shop)
	}
	if r := uitest.Run(uitest.ModelScreen(fleetsModel(findFleets())), 80, 24, "/", "ctrl+c"); !r.Quit {
		t.Error("ctrl+c in the filter did not quit")
	}

	_, typed := open("/", "j", "k", "q")
	if !strings.Contains(typed, "/ jkq▏") {
		t.Errorf("j, k and q did not go into the query:\n%s", typed)
	}
	_, back := open("/", "h", "u", "x", "backspace")
	if !strings.Contains(back, "/ hu▏") || !strings.Contains(back, "hub") {
		t.Errorf("backspace did not take a letter out:\n%s", back)
	}
}

// "/" is a key of the Fleets screen only where there are fleets to search, and
// the Fleets key bar offers it.
//
// What it costs when this fails: the bar offers a key that does nothing, or a
// machine with no fleet opens an empty filter.
func TestFindIsOfferedWhereItWorks(t *testing.T) {
	t.Parallel()
	foot := func(w World) string {
		lines := strings.Split(uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame, "\n")
		return lines[len(lines)-1]
	}
	if !strings.Contains(foot(findFleets()), "/  find") {
		t.Errorf("the Fleets key bar does not offer /: %q", foot(findFleets()))
	}
	empty := World{Version: "v0.5.0", Engine: EngineUp, Counted: true}
	if strings.Contains(foot(empty), "find") {
		t.Errorf("the key bar offers find with no fleet: %q", foot(empty))
	}
	if r := uitest.Run(uitest.ModelScreen(fleetsModel(empty)), 80, 24, "/"); strings.Contains(r.Frame, "╭─ Find") {
		t.Errorf("/ opened the filter with no fleet:\n%s", r.Frame)
	}
}

// ↵ on an agent Find lists opens on that agent: on what it needs of a person,
// else on its row of the start screen, and for one that runs, on its fleet's
// overview, which says so until it is opened again. ctrl+u empties what was
// typed.
//
// What it costs when this fails: a person finds an agent by name and lands on
// a screen that doesn't name it.
func TestFindOpensOnTheAgentPicked(t *testing.T) {
	t.Parallel()
	w := findFleets()
	w.Needs = []Need{{Fleet: "acme", Agent: "hub", Reason: "waits"}, {Fleet: "acme", Agent: "builder-1", Reason: "stalled"}}
	open := func(name string) (*Model, string) {
		m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return w }).Showing(w).
			Picking(func(_ context.Context, fleet string) Roster {
				return Roster{Fleet: fleet, Read: true, Members: []Member{{Name: "hub", Status: StatusOff}, {Name: "builder-2", Status: StatusRunning}, {Name: "Reviewer", Status: StatusOff}}}
			})
		keys := append([]string{"/", "x", "ctrl+u"}, strings.Split(name, "")...)
		s := uitest.ModelScreen(m)
		uitest.Run(s, 80, 24, keys...)
		cmd := m.openHit()
		if cmd != nil {
			m.Update(cmd())
		}
		return m, uitest.Run(s, 80, 24).Frame
	}
	if m, f := open("reviewer"); m.Screen() != ScreenStart || m.Picked() != "Reviewer" {
		t.Errorf("Reviewer, off, is not picked on the start screen:\n%s", f)
	}
	m, f := open("builder-2")
	if m.Screen() != ScreenFleet || !strings.Contains(f, "builder-2 is running.") {
		t.Errorf("builder-2, running, is not said to run on acme's overview:\n%s", f)
	}
	m.openFleet("acme")
	if f = m.View(); strings.Contains(f, "builder-2 is running.") {
		t.Errorf("acme opened again still speaks of the agent found:\n%s", f)
	}
	w.Fleets = w.Fleets[1:2] // acme alone
	if _, f = open("builder-1"); !strings.Contains(f, "▌› builder-1") {
		t.Errorf("builder-1's need, the second, is not the row selected:\n%s", f)
	}
}
