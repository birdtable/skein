package tui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// at is 10:00 on a made-up day, plus mins minutes.
func at(mins int) *time.Time {
	t := time.Date(2026, 12, 15, 10, mins, 0, 0, time.UTC)
	return &t
}

// row is an agent's row as the Start screen draws it over acmeRoster: its
// name in a column as wide as the longest, then its words.
func row(name, words string) string {
	return name + strings.Repeat(" ", len("web-builder-1")-len(name)) + "    " + words
}

// acmeRoster is acme's agents: three running under a cap of 6, two leads with
// agents waiting for them, one down, and one of each other status.
func acmeRoster() Roster {
	return Roster{Fleet: "acme", Cap: 6, Read: true, Members: []Member{
		{Name: "hub", Status: StatusRunning},
		{Name: "tester", Lead: "hub", Status: StatusRunning},
		{Name: "scribe", Lead: "hub", Status: StatusRunning},
		{Name: "web-lead", Lead: "hub", Status: StatusOff, Last: at(50), Started: at(-30)},
		{Name: "web-builder-1", Lead: "web-lead", Status: StatusOff},
		{Name: "web-builder-2", Lead: "web-lead", Status: StatusQueued},
		{Name: "web-fixer-1", Lead: "web-lead", Status: StatusOff, OnDemand: true},
		{Name: "api-lead", Lead: "hub", Status: StatusOff},
		{Name: "api-fixer-1", Lead: "api-lead", Status: StatusQueued},
		{Name: "api-fixer-2", Lead: "api-lead", Status: StatusDown, Last: at(2)},
		{Name: "api-builder-1", Lead: "api-lead", Status: StatusOff},
		{Name: "ops-fixer-1", Lead: "hub", Status: StatusOff, Last: at(40), Started: at(40)},
		{Name: "ops-fixer-2", Lead: "hub", Status: StatusHeld},
		{Name: "ops-builder-2", Lead: "hub"},
	}}
}

// startModel is the app on acme's overview with roster read for its Start
// screen, and the fleets each call asked for.
func startModel(roster Roster) (*Model, *[]string) {
	var asked []string
	w := fourFleets()
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(w).Reading(context.Background(), nil).
		Picking(func(_ context.Context, fleet string) Roster {
			asked = append(asked, fleet)
			return roster
		})
	return m, &asked
}

// The overview's "Start one agent …" opens the Start screen on that fleet:
// only the agents a start can act on, grouped by why a person would pick
// them, a lead's row saying how many start with it, the header the room
// under the fleet's cap, and the agent that went down selected.
//
// What it costs when this fails: a person who wants one agent back reads a
// list of every name, finds the crashed one by eye, and starts a lead not
// knowing it sets three more moving, or past a cap the screen did not show.
func TestStartOneAgentListsWhatAStartCanActOn(t *testing.T) {
	t.Parallel()
	m, asked := startModel(acmeRoster())
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "enter").Frame
	uitest.Golden(t, "start-80", f)
	if m.Screen() != ScreenStart || len(*asked) != 1 || (*asked)[0] != "acme" {
		t.Fatalf("enter on acme's Start one agent did not open Start on acme (screen %d, asked %v):\n%s", m.Screen(), *asked, f)
	}
	lines := strings.Split(f, "\n")
	if !strings.Contains(lines[2], "Start one agent") || !strings.Contains(lines[2], "11 not running · room for 3: 3 of 6 running") {
		t.Errorf("the header does not name the screen, what is not running and the room: %q", lines[2])
	}
	for _, want := range []string{
		"Type to filter. The 3 running aren't listed.",
		"Went down", "▌› " + row("api-fixer-2", "down"),
		"Others wait for it", row("web-lead", "off · starts 2 with it"), row("api-lead", "off · starts 2 with it"),
		"Off, a note wakes them", row("ops-fixer-1", "off"), "↓ 3 more: 2 queued · 1 unread",
	} {
		if !strings.Contains(f, want) {
			t.Errorf("the Start screen lacks %q:\n%s", want, f)
		}
	}
	for _, gone := range []string{"hub ", "tester", "scribe"} {
		if strings.Contains(strings.Join(lines[3:len(lines)-1], "\n"), " "+gone) {
			t.Errorf("a running agent, %s, is listed:\n%s", gone, f)
		}
	}
	if foot := lines[len(lines)-1]; !strings.Contains(foot, "type to filter") || !strings.Contains(foot, "esc  back") || !strings.HasSuffix(foot, "$ skein agent start api-fixer-2") {
		t.Errorf("the key bar is %q", foot)
	}
	if m.Picked() != "api-fixer-2" {
		t.Errorf("the selection is on %q, not the agent that went down", m.Picked())
	}
	tall := uitest.Run(s, 80, 40).Frame
	for _, want := range []string{"On demand, a note wakes them", row("web-fixer-1", "on demand"), "Held by you", row("web-builder-2", "queued    waits for web-lead"), "Unread"} {
		if !strings.Contains(tall, want) {
			t.Errorf("with room for every agent the Start screen lacks %q:\n%s", want, tall)
		}
	}
}

// Typing filters: every key that is a character joins the filter, q and j
// included, the closest match is selected and first, the rest keep their
// groups' order, backspace takes a character off, and esc clears the filter,
// then goes back to the overview.
//
// What it costs when this fails: a q typed into the filter quits the app, or
// the agent a person typed most of is not the one ↵ would act on.
func TestTypingFilters(t *testing.T) {
	t.Parallel()
	m, _ := startModel(acmeRoster())
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "enter", "a", "p", "i").Frame
	uitest.Golden(t, "start-filter-80", f)
	lines := strings.Split(f, "\n")
	if !strings.Contains(lines[2], "4 of 11 match api") {
		t.Errorf("the header does not count the matches: %q", lines[2])
	}
	order := []string{"▌› api-lead", "api-fixer-2", "api-builder-1", "api-fixer-1"}
	last := -1
	for _, o := range order {
		i := strings.Index(f, o)
		if i < last {
			t.Errorf("%q is out of order, want %v:\n%s", o, order, f)
		}
		last = i
	}
	if strings.Contains(f, "Went down") || strings.Contains(f, "web-lead") {
		t.Errorf("a heading or an agent the filter does not match shows:\n%s", f)
	}
	if foot := lines[len(lines)-1]; !strings.Contains(foot, "esc  clear") || !strings.HasSuffix(foot, "$ skein agent start api-lead") {
		t.Errorf("the key bar is %q", foot)
	}

	f = uitest.Run(s, 80, 24, "q", "j").Frame
	if m.Screen() != ScreenStart || !strings.Contains(f, "No agent's name holds apiqj.") {
		t.Errorf("q and j did not join the filter:\n%s", f)
	}
	f = uitest.Run(s, 80, 24, "backspace", "backspace", "down").Frame
	if m.Picked() != "api-fixer-2" {
		t.Errorf("down after the closest selects %q, not api-fixer-2:\n%s", m.Picked(), f)
	}
	uitest.Run(s, 80, 24, "esc")
	if m.Screen() != ScreenStart || m.Picked() != "api-fixer-2" || strings.Contains(uitest.Run(s, 80, 24).Frame, "match") {
		t.Errorf("esc did not clear the filter and go back to the default pick (screen %d, on %q)", m.Screen(), m.Picked())
	}
	uitest.Run(s, 80, 24, "esc")
	if m.Screen() != ScreenFleet || m.Fleet() != "acme" {
		t.Errorf("esc with no filter did not go back to acme's overview (screen %d)", m.Screen())
	}
}

// With no agent down, the Start screen opens on the agent last started, never
// one only because its call is newer; with no start read, on the first row.
//
// What it costs when this fails: ↵ on opening starts an agent the person did
// not last start.
func TestTheDefaultIsTheLastStartedWithNoneDown(t *testing.T) {
	t.Parallel()
	r := acmeRoster()
	r.Members[9].Status = StatusOff
	m, _ := startModel(r)
	uitest.Run(uitest.ModelScreen(m), 80, 24, "enter")
	if m.Picked() != "ops-fixer-1" {
		t.Errorf("with none down the selection is on %q, not ops-fixer-1, the last started", m.Picked())
	}
	for i := range r.Members {
		r.Members[i].Started = nil
	}
	m, _ = startModel(r)
	uitest.Run(uitest.ModelScreen(m), 80, 24, "enter")
	if m.Picked() != "web-lead" {
		t.Errorf("with no start read the selection is on %q, not the first row", m.Picked())
	}
}

// The header says the room under the fleet's cap in numbers: none at the cap,
// unread where the cap was not read, and the screen says why the roster was
// not read, never an empty list (R5).
//
// What it costs when this fails: a person picks an agent the cap will refuse,
// or reads an unread fleet as one with nothing to start.
func TestTheRoomAndAnUnreadRoster(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cap  int
		want string
	}{{3, "no room: 3 of 3 running"}, {2, "no room: 3 of 2 running"}, {0, "room unread"}} {
		r := acmeRoster()
		r.Cap = c.cap
		m, _ := startModel(r)
		if f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame; !strings.Contains(strings.Split(f, "\n")[2], c.want) {
			t.Errorf("cap %d: the header is %q, not %q", c.cap, strings.Split(f, "\n")[2], c.want)
		}
	}
	m, _ := startModel(Roster{Fleet: "acme", Why: "the Engine did not answer"})
	f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame
	if !strings.Contains(f, "Couldn't read acme's agents: the Engine did not answer") || strings.Contains(f, "Type to filter") {
		t.Errorf("an unread roster does not say why, or reads as a list:\n%s", f)
	}
	if foot := strings.Split(f, "\n")[23]; !strings.HasSuffix(foot, "$ skein fleet show") {
		t.Errorf("with no agent to pick the key bar is %q", foot)
	}
}

// What does not fit is one counted row, by what the agents left out are,
// and the list grows with the terminal.
//
// What it costs when this fails: agents below the panel's edge are cut
// silently, and a person decides the one they want does not exist.
func TestWhatDoesNotFitIsCounted(t *testing.T) {
	t.Parallel()
	m, _ := startModel(acmeRoster())
	f := uitest.Run(uitest.ModelScreen(m), 80, 16, "enter").Frame
	if !strings.Contains(f, "↓ 8 more: 3 off · 1 on demand · 1 held by you · 2 queued · 1 unread") {
		t.Errorf("at 16 lines the agents left out are not counted:\n%s", f)
	}
	if f := uitest.Run(uitest.ModelScreen(m), 80, 30).Frame; strings.Contains(f, " more: ") {
		t.Errorf("at 30 lines a row is still counted out:\n%s", f)
	}
}

// A fleet of 28 agents in a small window: the Start screen says how many are
// out of view, below the list and, once it scrolls, above it, and the arrows
// reach every one of them, each the agent ↵ would start.
//
// What it costs when this fails: with more agents than lines, a person is not
// told the rest exist, or can't start one of them from the app.
func TestAnyOfTwentyEightAgentsCanBePickedInASmallWindow(t *testing.T) {
	t.Parallel()
	const n = 28
	r := Roster{Fleet: "acme", Cap: n, Read: true}
	for i := range n {
		r.Members = append(r.Members, Member{Name: fmt.Sprintf("agent-%02d", i), Status: StatusOff})
	}
	counted := regexp.MustCompile(`([↑↓]) (\d+) more`)
	name := regexp.MustCompile(`agent-\d\d   `)
	for i := range n {
		m, _ := startModel(r)
		keys := append([]string{"enter"}, slices.Repeat([]string{"down"}, i)...)
		f := uitest.Run(uitest.ModelScreen(m), 80, 16, keys...).Frame
		want := fmt.Sprintf("agent-%02d", i)
		if m.picked() != want || !strings.Contains(f, "› "+want) {
			t.Errorf("%d down: %q is picked, want %s selected on the screen:\n%s", i, m.picked(), want, f)
		}
		shown, out := len(name.FindAllString(f, -1)), map[string]int{}
		for _, c := range counted.FindAllStringSubmatch(f, -1) {
			k, err := strconv.Atoi(c[2])
			if err != nil {
				t.Fatal(err)
			}
			out[c[1]] = k
		}
		if shown == 0 || shown+out["↑"]+out["↓"] != n {
			t.Errorf("%d down: %d agents are shown, %d counted above and %d below, want %d in all:\n%s", i, shown, out["↑"], out["↓"], n, f)
		}
		if i == 0 && (out["↑"] != 0 || out["↓"] == 0) || i == n-1 && (out["↑"] == 0 || out["↓"] != 0) {
			t.Errorf("%d down: %d counted above and %d below:\n%s", i, out["↑"], out["↓"], f)
		}
	}
}

// The overview's Start one agent shows where an agent is not running, and
// ↵ is on the key bar only while the row selected opens a screen.
//
// What it costs when this fails: a fleet with every agent running offers a
// list of none, or the bar offers ↵ on a row that does nothing.
func TestTheOverviewOpensStartOneAgent(t *testing.T) {
	t.Parallel()
	w := fourFleets()
	m := New(widgets.Look{Plain: true}).Showing(w)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "down", "down", "enter", "down").Frame
	if !strings.Contains(f, "▌› Start one agent …") || !strings.Contains(strings.Split(f, "\n")[23], "↵  start …") {
		t.Errorf("below tidy's own start, Start one agent is not selected with ↵ on the bar:\n%s", f)
	}
	needs := uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(threeNeeds()))
	if f := uitest.Run(needs, 80, 24).Frame; strings.Contains(strings.Split(f, "\n")[23], "↵") {
		t.Errorf("↵ is on the bar for a need, which opens nothing:\n%s", f)
	}
	if f := uitest.Run(needs, 80, 24, "down", "down").Frame; !strings.Contains(f, "▌› Start one agent …") || !strings.Contains(strings.Split(f, "\n")[23], "↵  start …") {
		t.Errorf("below the needs, Start one agent is not selected with ↵ on the bar:\n%s", f)
	}
	w.Fleets[0].Running = 3
	if f := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).Showing(w)), 80, 24, "down", "enter").Frame; !strings.Contains(tabsLine(f), "[tidy]") || strings.Contains(f, "Start one agent") {
		t.Errorf("tidy, every agent running, offers Start one agent:\n%s", f)
	}
}
