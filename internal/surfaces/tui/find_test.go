package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"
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
// agent and its fleet, and the key bar's command follows the row. Enter leaves
// the filter for the agent's fleet, and esc closes the filter with nothing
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
	if m.Fleet() != "acme" || strings.Contains(down, "╭─ Find") {
		t.Errorf("enter did not leave the filter for acme's overview:\n%s", down)
	}

	m, esc := open("/", "h", "esc")
	if m.Screen() != ScreenFleets || strings.Contains(esc, "╭─ Find") {
		t.Errorf("esc opened an agent or kept the filter:\n%s", esc)
	}
	if m, f := open("/", "z", "enter"); m.Screen() != ScreenFleets || !strings.Contains(f, "╭─ Find") {
		t.Errorf("enter with no hit left the filter:\n%s", f)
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

// ↵ on an agent Find lists opens that agent's own screen, whatever it is doing
// and whatever it needs, with the command that shows it beside the keys. esc
// goes back to Fleets where Find was opened there, else to a screen of the
// agent's own fleet: never to another agent's, nor another fleet's.
//
// What it costs when this fails: a person finds an agent by name and has to
// find it again on the next screen.
func TestFindOpensTheAgentsScreen(t *testing.T) {
	t.Parallel()
	w := findFleets()
	w.Needs = []Need{{Fleet: "acme", Agent: "Reviewer", Reason: "waits", Verb: VerbAnswer}}
	for _, c := range []struct {
		name  string
		from  func(*Model)
		types string
		want  Hit
		back  Screen
	}{
		{"Fleets, an agent that needs you", func(*Model) {}, "reviewer", Hit{"acme", "Reviewer"}, ScreenFleets},
		{"its fleet's overview", func(m *Model) { m.openFleet("acme") }, "builder-2", Hit{"acme", "builder-2"}, ScreenFleet},
		{"another fleet's overview", func(m *Model) { m.openFleet("acme") }, "check", Hit{"shop", "checkout-fixer"}, ScreenFleet},
		{"its fleet's agents", func(m *Model) { m.openAgents("acme") }, "builder-2", Hit{"acme", "builder-2"}, ScreenAgents},
		{"another fleet's agents", func(m *Model) { m.openAgents("acme") }, "check", Hit{"shop", "checkout-fixer"}, ScreenFleet},
		{"another agent, opened from Fleets", func(m *Model) { m.openAgentIn("acme", "hub") }, "check", Hit{"shop", "checkout-fixer"}, ScreenFleets},
		{"another agent, opened from the tree", func(m *Model) { m.openAgents("acme"); m.openAgent("hub") }, "builder-2", Hit{"acme", "builder-2"}, ScreenAgents},
	} {
		m := fleetsModel(w).Reading(t.Context(), nil).Opening(&oneAgent{})
		s := uitest.ModelScreen(m)
		uitest.Run(s, 100, 24)
		c.from(m)
		uitest.Run(s, 100, 24, append([]string{"/", "x", "ctrl+u"}, strings.Split(c.types, "")...)...)
		has(t, m.View(), "╭─ Find", "$ skein agent show "+c.want.Agent)
		if cmd := pressed(m); m.Screen() != ScreenAgent || (Hit{m.fleet, m.one.name}) != c.want || cmd == nil {
			t.Errorf("from %s: ↵ opens screen %v on %q of %q, not %v", c.name, m.Screen(), m.one.name, m.fleet, c.want)
		}
		uitest.Run(s, 100, 24, "esc")
		if m.Screen() != c.back || m.fleet != c.want.Fleet {
			t.Errorf("from %s: esc goes to screen %v of %q, not %v of %q", c.name, m.Screen(), m.fleet, c.back, c.want.Fleet)
		}
	}
}
