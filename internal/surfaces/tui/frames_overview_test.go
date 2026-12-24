package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// planned is m with what a start of fleet brings up read: s.
func planned(m *Model, s Soon) *Model {
	return m.Planning(func(context.Context, string) (Soon, bool) { return s, true })
}

// A fleet at rest is the agreed page's: this folder's says who its start brings
// up, another's where it is.
//
// What it costs when this fails: a person starts a fleet without knowing how
// many agents that starts, or the screen is not the one that was agreed.
func TestAFleetAtRestIsThePages(t *testing.T) {
	t.Parallel()
	for id, press := range map[string][]string{"1.2": nil, "5.2": {"right"}} {
		w := pageWorld()
		m := planned(pageApp(t, w).OpenHere(), Soon{Now: []string{"hub", "steward"}, Then: []Behind{{"e2e", "hub"}}, Later: 25})
		if cmd := m.Update(worldMsg{world: w, counts: true}); cmd == nil {
			t.Fatal("the overview at rest reads nothing")
		}
		m.Update(m.readSoonNow(t))
		frame := pageDraws(m, press...)
		uitest.Golden(t, "frame-"+id+"-80", frame)
		pageframe.Same(t, id, frame)
	}
}

// readSoonNow is the plan of the fleet on show, read at once.
func (m *Model) readSoonNow(t *testing.T) soonMsg {
	t.Helper()
	m.soon = soonRead{}
	cmd := m.readSoon()
	if cmd == nil {
		t.Fatal("the plan of a fleet at rest is not read")
	}
	msg, _ := cmd().(soonMsg)
	return msg
}

// What a start brings up is said in words that stay true for one agent, for
// none, and where some wait for room, and nothing is said where the plan could
// not be read or the fleet is another folder's.
//
// What it costs when this fails: the screen promises agents that won't start.
func TestWhatAStartBringsUp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		soon   Soon
		agents int
		want   []string
	}{
		"one":        {Soon{Now: []string{"hub"}}, 1, []string{"Start brings up hub now."}},
		"many":       {Soon{Now: []string{"a", "b", "c", "d"}, Room: 2}, 6, []string{"Start brings up a, b and 2 more now; 2 wait for room."}},
		"two leads":  {Soon{Now: []string{"a"}, Then: []Behind{{"b", "a"}, {"c", "b"}}, Room: 1}, 4, []string{"Start brings up a now, and b once a is ready, and c once b is ready; 1 waits for room."}},
		"one later":  {Soon{Now: []string{"a"}, Later: 1}, 2, []string{"Start brings up a now.", "The other starts when its lead gives it work."}},
		"some left":  {Soon{Now: []string{"a"}, Later: 2}, 4, []string{"Start brings up a now.", "2 more start when their lead gives them work."}},
		"one of two": {Soon{Now: []string{"a"}, Later: 1}, 4, []string{"Start brings up a now.", "1 more starts when its lead gives it work."}},
		"nobody":     {Soon{Later: 3}, 3, nil},
	} {
		if got := c.soon.says(c.agents); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, not %q", name, got, c.want)
		}
	}
	w := pageWorld()
	m := pageApp(t, w).Planning(func(context.Context, string) (Soon, bool) { return Soon{Now: []string{"hub"}}, false }).OpenHere().Showing(w)
	m.Update(m.readSoonNow(t))
	if f := pageDraws(m); strings.Contains(f, "brings up") || !strings.Contains(f, "None of acme's 28 agents is running.") {
		t.Errorf("a plan nobody could read is told:\n%s", f)
	}
	m.openFleet("shop")
	if m.readSoon() != nil {
		t.Error("another folder's fleet is planned, though its overview says nothing of it")
	}
}

// Settings says each warning in full, and Run log the log's end, scrolled by a
// row; esc goes back to the overview, on the row that opened it. A log nobody
// could read says why.
//
// What it costs when this fails: a warning is counted and never told, or the log
// opens on lines written hours ago.
func TestTheOverviewOpensWhatIsRead(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	lines := []string{"the first line"}
	for range 40 {
		lines = append(lines, "NOW (hub): at work")
	}
	lines = append(lines, "the last line")
	why := ""
	m := pageApp(t, w).Logging(func(context.Context, string) ([]string, string) { return lines, why }).OpenHere().Showing(w)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "down", "down", "down", "enter").Frame
	has(t, f, "╭─ Settings ─", "2 warnings", "3 deny rules read the whole command line", "esc  back", "$ skein fleet check")
	f = uitest.Run(s, 80, 24, "esc").Frame
	has(t, f, "▌› Settings …        skein.toml · 2 warnings, seen")
	uitest.Run(s, 80, 24, "down")
	m.Update(m.openRunLog()())
	f = uitest.Run(s, 80, 24).Frame
	has(t, f, "╭─ Run log ─", "the last line")
	if strings.Contains(f, "the first line") {
		t.Errorf("42 lines fit in 24:\n%s", f)
	}
	keys := make([]string, 60)
	for i := range keys {
		keys[i] = "up"
	}
	has(t, uitest.Run(s, 80, 24, keys...).Frame, "the first line")
	has(t, uitest.Run(s, 80, 24, "esc").Frame, "▌› Run log …")
	lines, why = nil, "no remote"
	m.Update(m.openRunLog()())
	has(t, uitest.Run(s, 80, 24).Frame, "The run log is unread: no remote")
}

// A fleet at work is one list on the agreed page: what happened since the person
// last looked and what runs, in a line each, then every agent that runs, those
// that need a person first with why, and one row for those that don't run.
//
// What it costs when this fails: a person can't see at once who waits on them
// and who works, or the screen is not the one that was agreed.
func TestAFleetAtWorkIsOneList(t *testing.T) {
	t.Parallel()
	w := pageBusy()
	evening := func(at *time.Time) *time.Time {
		if at == nil {
			return nil
		}
		later := at.Add(10 * time.Hour)
		return &later
	}
	w.At = w.At.Add(10 * time.Hour)
	for i := range w.Needs {
		w.Needs[i].Since = evening(w.Needs[i].Since)
	}
	for i := range w.Fleets[0].Runs {
		w.Fleets[0].Runs[i].Since = evening(w.Fleets[0].Runs[i].Since)
	}
	m := pageApp(t, w).Entering().OpenHere().Showing(w)
	m.sawSettingsOf("acme", "skein.toml: 3 deny rules read the whole command line")
	looked := time.Date(2026, 12, 10, 19, 42, 0, 0, time.Local)
	m.Update(sinceMsg{Since{Fleet: "acme", Looked: looked, Read: w.At, Failed: []Happened{{Agent: "api-lead", Reason: "start: no room", Start: true}}, Exited: []string{"api-fixer-2"}}})
	m.Saving(allClean).Update(readMsg{})
	m.hasWork(allClean(t.Context(), "acme"))
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24).Frame
	uitest.Golden(t, "frame-3.2-80", f)
	pageframe.Same(t, "3.2", f)
	if strings.Contains(f, "Agents …") || strings.Contains(f, "Needs you") {
		t.Errorf("the agents are listed twice over:\n%s", f)
	}
	for range 5 { // past the two that need a person, and three that run
		uitest.Run(s, 80, 24, "down")
	}
	if p, _ := m.overOn(); p.run != "steward" {
		t.Errorf("down five from hub is %+v, not steward", p)
	}
	if uitest.Run(s, 80, 24, "down", "enter"); m.Screen() != ScreenAgents {
		t.Errorf("↵ on Not running opened %v, not the agents", m.Screen())
	}
}

// Entering is m with a hand that can take a person into a session.
func (m *Model) Entering() *Model { return m.Acting(&enteringHand{}) }

// sawSettingsOf is fleet's settings opened when they had warnings alone.
func (m *Model) sawSettingsOf(fleet string, warnings ...string) {
	m.warned = map[string][]string{fleet: warnings}
}

// A queue skein stopped starting is the agreed page's: why nothing starts by
// itself, and the Engine's page selected, which says it and starts it again. With
// nobody queued it is said too, and with nobody running the fleet's own start is
// offered first.
//
// What it costs when this fails: agents stay queued for good while the app says
// they start by themselves.
func TestAStoppedQueueIsThePages(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	ago := func(d time.Duration) *time.Time { t := w.At.Add(-d); return &t }
	f := &w.Fleets[1]
	f.Running, f.Queued, f.Off, f.Keeps, f.Ends = 4, 3, 23, KeepsStopped, 5
	f.StoppedAt = time.Date(2026, 12, 10, 13, 2, 0, 0, time.Local)
	f.Runs = []AtWork{{Agent: "lead", State: "working", Since: ago(20 * time.Minute)}, {Agent: "builder-1", State: "idle", Since: ago(3 * time.Minute)}}
	m := pageApp(t, w).Showing(w)
	m.openFleet("shop")
	frame := pageDraws(m)
	uitest.Golden(t, "frame-7.9-80", frame)
	pageframe.Same(t, "7.9", frame)
	if uitest.Run(uitest.ModelScreen(m), 80, 24, "enter"); m.Screen() != ScreenMac || m.macPage != macEngine {
		t.Errorf("↵ opened %v on %q, not the Engine's page", m.Screen(), m.macPage)
	}
	f.Queued, f.Off = 0, 26
	m = pageApp(t, w).Showing(w)
	m.openFleet("shop")
	has(t, inLine(pageDraws(m)), "No agent will start by itself: shop's queue stopped at 13:02, after its agents ended 5 times.", "Not running 26 … 26 off")
	f.Running, f.Off, f.Runs = 0, 30, nil
	m = pageApp(t, w).Showing(w)
	m.openFleet("shop")
	has(t, inLine(pageDraws(m)), "None of shop's 30 agents is running.", "No agent will start by itself", "▌› Start shop Open the Engine …")
}

// A fleet's start under way is the agreed page's: the Engine where the start
// brings it up, then each agent of the plan, resuming, starting or waiting for
// its lead, with nothing to choose. Those that are up say so, and an agent the
// plan did not name is there too.
//
// What it costs when this fails: a person watches one line for a minute and
// can't tell which agent is slow.
func TestAFleetsStartUnderWayIsThePages(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	w.Engine = EngineNeverRan
	off := false
	h := &recordingHand{dids: []Did{{OK: true, Says: "started 3"}}}
	m := planned(pageApp(t, w).Acting(h).OpenHere(), Soon{Now: []string{"hub", "steward"}, Resumes: []string{"hub"}, Then: []Behind{{"e2e", "hub"}}, Later: 25, AtLogin: &off})
	m.Reading(t.Context(), func(context.Context, bool) World { return w })
	m.Showing(w)
	m.Update(m.readSoonNow(t))
	if pageDraws(m); pressed(m) == nil {
		t.Fatal("↵ does not start the fleet")
	}
	has(t, inLine(pageDraws(m)), "Engine ◐ starting", "hub · waits its turn")
	tick := func(s int) {
		m.Update(tickMsg{began: m.engine.ran.began, at: m.engine.ran.began.Add(time.Duration(s) * time.Second)})
	}
	read := func(runs ...AtWork) {
		w = pageWorld()
		w.Fleets[0].Running, w.Fleets[0].Off, w.Fleets[0].Runs = len(runs), 28-len(runs), runs
		m.Update(worldMsg{world: w, counts: true})
	}
	tick(1)
	read(AtWork{Agent: "hub", State: "starting"})
	tick(3)
	read(AtWork{Agent: "hub", State: "starting"}, AtWork{Agent: "steward", State: "starting"})
	tick(5)
	m.following.engineUp = 900 * time.Millisecond
	frame := pageDraws(m)
	uitest.Golden(t, "frame-1.3-80", frame)
	pageframe.Same(t, "1.3", frame)
	if pressed(m) != nil || m.Screen() != ScreenFleet {
		t.Error("a start under way has a row to choose")
	}
	read(AtWork{Agent: "hub", State: "working"}, AtWork{Agent: "steward", State: "idle"}, AtWork{Agent: "e2e", State: "starting"}, AtWork{Agent: "web", State: "idle"})
	has(t, inLine(pageDraws(m)), "hub ✓ up steward ✓ up e2e ◐ starting web ✓ up")
	m.Update(engineMsg{of: "acme", did: Did{OK: true, Says: "started 3"}})
	if f := pageDraws(m); strings.Contains(f, "Starting acme") || strings.Contains(f, "Engine starting") {
		t.Errorf("a start that ended is still under way:\n%s", f)
	}
}

// startedPage is the page's fleet on its overview, its start just ended as
// agents say, with what runs since.
func startedPage(t *testing.T, w World, agents ...AgentDid) *Model {
	t.Helper()
	h := &enteringHand{dids: []Did{{OK: true, Says: "started", Agents: agents}}}
	src := &oneAgent{read: AgentRead{In: "Superset", Read: true}}
	m := planned(pageApp(t, w).Acting(h).Opening(src).OpenHere(), Soon{Now: []string{"hub", "steward"}, Then: []Behind{{"e2e", "hub"}}})
	m.Reading(t.Context(), func(context.Context, bool) World { return w })
	m.Showing(pageWorld())
	m.Update(m.readSoonNow(t))
	if pressed(m) == nil {
		t.Fatal("↵ does not start the fleet")
	}
	m.Update(engineMsg{of: "acme", did: h.dids[0]})
	m.Update(worldMsg{world: w, counts: true})
	m.Update(talkMsg{read: AgentRead{Fleet: "acme", Name: m.engine.end.talk, In: "Superset", Read: true}})
	return m
}

// How a fleet's start ended is the agreed page's: all up, each by name, the one
// that followed its lead among them, with the first one's session to open; and
// one that failed, with why, its start to try again and its log.
//
// What it costs when this fails: a person is told that the fleet started, and
// finds out by hours of silence which agent did not.
func TestHowAFleetsStartEndedIsThePages(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	now := w.At
	f := &w.Fleets[0]
	f.Names, f.Keeps = []string{"hub", "steward", "e2e", "api-fixer-2"}, KeepsYes
	f.Running, f.Queued, f.Off, f.Down = 3, 10, 14, 1
	f.DownNames, f.DownAt = []string{"api-fixer-2"}, time.Date(2026, 12, 10, 10, 2, 0, 0, time.Local)
	f.Runs = []AtWork{{"hub", "working", &now}, {"steward", "idle", &now}, {"e2e", "idle", &now}}
	m := startedPage(t, w, AgentDid{Agent: "hub", Result: AgentResumed}, AgentDid{Agent: "steward", Result: AgentStarted}, AgentDid{Agent: "e2e"})
	frame := pageDraws(m)
	uitest.Golden(t, "frame-1.4-80", frame)
	pageframe.Same(t, "1.4", frame)
	has(t, inLine(frame), "✓ Started hub (it resumed its conversation), steward and e2e. Crashes restart until you stop it.", "› Talk to hub Superset, tab hub")
	if pressed(m); len(m.hand.(*enteringHand).entered) != 1 {
		t.Error("↵ does not go into hub's session")
	}

	w = pageWorld()
	f = &w.Fleets[0]
	f.Names, f.NeedsYou, f.Running, f.Off, f.Queued, f.Down = []string{"hub", "steward", "e2e"}, 1, 1, 25, 1, 1
	f.Runs = []AtWork{{"steward", "idle", &now}}
	w.Needs = []Need{{Fleet: "acme", Agent: "hub", Reason: "didn't start", Verb: VerbOpen}}
	m = startedPage(t, w, AgentDid{Agent: "hub", Result: AgentFailed, Why: "skein waited 30 s for the Engine, then gave up"}, AgentDid{Agent: "steward", Result: AgentStarted}, AgentDid{Agent: "e2e"})
	frame = pageDraws(m)
	uitest.Golden(t, "frame-1.3b-80", frame)
	pageframe.Same(t, "1.3b", frame)
	pageDraws(m, "down")
	if pressed(m); m.Screen() != ScreenAgent || !m.one.logs || m.one.name != "hub" {
		t.Error("hub's log does not open")
	}
	pageDraws(m, "esc", "esc")
	m.act = 0
	if pressed(m); m.Screen() != ScreenStarting || m.run.agent != "hub" {
		t.Error("↵ does not try hub again")
	}
}

// When the row under the selection goes, the selection never comes to stand on
// Stop, whose ↵ stops the fleet with no other question.
//
// What it costs when this fails: an agent ends as a person presses ↵ on it, and
// the whole fleet stands down.
func TestTheSelectionNeverDriftsOntoStop(t *testing.T) {
	t.Parallel()
	world := func(runs ...string) World {
		w := pageWorld()
		f := &w.Fleets[0]
		f.Agents, f.Running, f.Off = len(runs), len(runs), 0
		for _, a := range runs {
			f.Runs = append(f.Runs, AtWork{Agent: a, State: "idle"})
		}
		return w
	}
	m := pageApp(t, world("hub", "web")).OpenHere().Showing(world("hub", "web"))
	pageDraws(m, "down")
	if p, _ := m.overOn(); p.run != "web" {
		t.Fatalf("the selection is on %+v", p)
	}
	m.Showing(world("hub"))
	if p, _ := m.overOn(); p.run != "hub" {
		t.Errorf("web went, and the selection is on %+v", p)
	}
}

// editingHand is a Hand that opens files in an editor, and keeps which.
type editingHand struct {
	recordingHand
	opened []string
}

func (h *editingHand) Edit(_ context.Context, path string, line int) ExecCommand {
	h.opened = append(h.opened, path+":"+strconv.Itoa(line))
	return noExec{}
}

// A fleet's settings are the agreed page's: whether its files are sound, a row a
// warning, and one warning on its own with what is written, why it is wrong and
// what to write instead. ↵ opens the file at its line, in the person's editor,
// and an app that opens none offers it on no row.
//
// What it costs when this fails: a person is told that something is wrong with
// their settings and not where, or what to write.
func TestAFleetsSettingsAreThePages(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	w.Fleets[0].File = "/src/acme/skein.toml"
	h := &editingHand{}
	m := pageApp(t, w).Acting(h).OpenHere().Showing(w)
	m.sawSettingsOf("acme", w.Fleets[0].Warnings...)
	m.openSettings()
	frame := pageDraws(m)
	uitest.Golden(t, "frame-7.1-80", frame)
	pageframe.Same(t, "7.1", frame)
	pressed(m)
	frame = pageDraws(m)
	uitest.Golden(t, "frame-7.2-80", frame)
	pageframe.Same(t, "7.2", frame)
	if pressed(m); !slices.Equal(h.opened, []string{"/src/acme/skein.toml:85"}) {
		t.Errorf("↵ opens %q", h.opened)
	}
	has(t, pageDraws(m, "down"), "› Leave it", "↵  leave")
	pressed(m)
	has(t, pageDraws(m, "down", "down"), "╭─ Settings ─", "› Open skein.toml …")
	if pressed(m); len(h.opened) != 2 || h.opened[1] != "/src/acme/skein.toml:0" {
		t.Errorf("the last row opens %q", h.opened)
	}
	pageDraws(m, "up", "enter")
	has(t, pageDraws(m), "Settings › kinds/orchestrator.md", "› Open orchestrator.md", "Leave it")
	pageDraws(m, "esc", "esc")
	if m.Screen() != ScreenFleet {
		t.Error("esc does not go back to the list, then the overview")
	}

	shows := pageApp(t, w).OpenHere().Showing(w)
	shows.openSettings()
	if f := pageDraws(shows); strings.Contains(f, "Open skein.toml") {
		t.Errorf("an app that opens no file offers to:\n%s", f)
	}
}

// A fleet at rest says the notes that wait for its agents, three of them and
// how many more: no row of an agent is there to say them.
//
// What it costs when this fails: a note sent to an agent that doesn't run is
// seen by nobody until the agent starts.
func TestAFleetAtRestSaysItsHeldNotes(t *testing.T) {
	t.Parallel()
	draws := func(held ...string) string {
		w := pageWorld()
		for i := range w.Fleets {
			if w.Fleets[i].Here {
				w.Fleets[i].Held = held
			}
		}
		return pageDraws(pageApp(t, w).OpenHere())
	}
	uitest.Golden(t, "frame-held-at-rest-80", draws("hub   held: send-1 from operator, held 2h5m"))
	five := draws("hub   held: a", "hub   held: b", "e2e   held: c", "e2e   held: d", "e2e   held: e")
	if !strings.Contains(five, "held: c") || strings.Contains(five, "held: d") || !strings.Contains(five, "2 more notes held: skein fleet show") {
		t.Errorf("five notes are drawn as:\n%s", five)
	}
}
