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
	m.hasWork("acme", allClean(t.Context(), "acme"))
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

// pageAgents are the page's fleet as its stop finds it.
func pageAgents() []string {
	return []string{"hub", "web-builder", "web-lead", "ops-designer", "e2e", "steward"}
}

// allClean is each agent of the page's fleet running, with its work saved.
func allClean(context.Context, string) []Work {
	none := 0
	var out []Work
	for _, a := range pageAgents() {
		out = append(out, Work{Agent: a, Dirty: &none, Unpushed: &none})
	}
	return out
}

// leftClean is each agent of the page's fleet as it was once down, with its work
// saved, but for those named, whose pushes were not read.
func leftClean(unread ...string) []Work {
	none := 0
	var out []Work
	for _, a := range pageAgents() {
		w := Work{Agent: a, Dirty: &none, Unpushed: &none, Down: true}
		if slices.Contains(unread, a) {
			w.Unpushed = nil
		}
		out = append(out, w)
	}
	return out
}

// hasWork answers the read of fleet's work that is under way.
func (m *Model) hasWork(fleet string, work []Work) {
	m.seeWork(workMsg{fleet: fleet, seq: m.work.seq, work: work})
}

// Stopping a fleet is the agreed page's: the row says who would stay up, each
// agent is down or finishing its turn, and the end says that nothing was lost,
// or who still runs and why, with the choice that changes nothing first.
//
// What it costs when this fails: a person stops a fleet for the night and does
// not learn that an agent with unsaved work still runs, or thinks work was lost.
func TestStoppingAFleetIsThePages(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	ago := func(d time.Duration) *time.Time { at := w.At.Add(-d); return &at }
	f := &w.Fleets[0]
	f.Names, f.Keeps, f.Running, f.Off = []string{"hub", "web-builder", "web-lead", "ops-designer", "e2e", "steward"}, KeepsYes, 6, 22
	f.Runs = []AtWork{{"hub", "working", ago(0)}, {"web-lead", "idle", ago(5 * time.Minute)}, {"ops-designer", "idle", ago(12 * time.Minute)}, {"e2e", "idle", ago(40 * time.Minute)}, {"steward", "idle", ago(2 * time.Hour)}, {"web-builder", "working", ago(2 * time.Minute)}}
	full := *f
	off := false
	h := &enteringHand{dids: []Did{{OK: true, Says: "6 stood down clean"}, {OK: true}}}
	m := planned(pageApp(t, w).Acting(h).Opening(&oneAgent{}).Saving(allClean).OpenHere(), Soon{AtLogin: &off})
	m.Reading(t.Context(), func(context.Context, bool) World { return w })
	m.Showing(w)
	m.hasWork("acme", allClean(t.Context(), "acme"))
	pageDraws(m)
	m.act = slices.IndexFunc(m.overPicks(), func(p overPick) bool { return p.act.stops })
	frame := pageDraws(m)
	uitest.Golden(t, "stop-row-80", frame) // the page's 6.1, whose list 3.2 replaced
	pageframe.Same(t, "6.1", frame, "brand", "tabs", "title", "keys", "command")
	has(t, inLine(frame), "› Stop acme stands 6 down; none has unsaved work")
	cmd := pressed(m)
	if cmd == nil {
		t.Fatal("↵ does not stop the fleet")
	}

	w = pageWorld()
	w.Fleets[0] = full
	w.Fleets[0].Runs, w.Fleets[0].Running, w.Fleets[0].Off = full.Runs[5:], 1, 27
	m.Update(worldMsg{world: w, counts: true})
	m.hasWork("acme", leftClean("e2e", "steward"))
	frame = pageDraws(m)
	uitest.Golden(t, "frame-6.2-80", frame)
	pageframe.Same(t, "6.2", frame)
	if pressed(m) != nil {
		t.Error("a stop under way has a row to choose")
	}
	stopping := *m

	ended := time.Date(2026, 12, 10, 19, 42, 0, 0, time.Local)
	var down []AgentDid
	for _, r := range full.Runs {
		down = append(down, AgentDid{Agent: r.Agent, Result: AgentDown})
	}
	w = pageWorld()
	w.Fleets[0].Log = false
	m.sawSettingsOf("acme", w.Fleets[0].Warnings...)
	m.Update(fleetStopMsg{fleet: "acme", did: Did{OK: true, Agents: down}, at: ended})
	m.Update(worldMsg{world: w, counts: true})
	m.Update(m.readSoonNow(t))
	has(t, inLine(pageDraws(m)), "Stopped at 19:42. Nothing was left uncommitted.") // two pushes were not read
	m.hasWork("acme", leftClean())
	frame = pageDraws(m)
	uitest.Golden(t, "frame-6.3-80", frame)
	pageframe.Same(t, "6.3", frame)

	m = &stopping
	down[5] = AgentDid{Agent: "web-builder", Result: AgentKept, Why: "can't push: origin refused it (no write access to the repo)"}
	w = pageWorld()
	w.Fleets[0] = full
	w.Fleets[0].Runs, w.Fleets[0].Running, w.Fleets[0].Off, w.Fleets[0].NeedsYou = full.Runs[5:], 1, 27, 1
	m.Update(fleetStopMsg{fleet: "acme", did: Did{Says: "1 refused", Agents: down}, at: ended})
	m.Update(worldMsg{world: w, counts: true})
	m.Update(talkMsg{read: AgentRead{Fleet: "acme", Name: "web-builder", In: "Superset", Read: true}})
	has(t, inLine(pageDraws(m)), "5 stood down, with nothing uncommitted.")
	m.hasWork("acme", leftClean())
	frame = pageDraws(m)
	uitest.Golden(t, "frame-6.4-80", frame)
	pageframe.Same(t, "6.4", frame)
	if pressed(m); m.Screen() != ScreenFleet || len(m.stopKept(w.Fleets[0])) > 0 || len(h.ran) > 0 {
		t.Errorf("leaving it running does something: %q", h.ran)
	}
}

// The Stop row never says that work is saved where it was not read, and says
// who would stay up.
//
// What it costs when this fails: a person stops a fleet on the word that all is
// saved, from a reading nobody made (R5).
func TestTheStopRowSaysWhatWasRead(t *testing.T) {
	t.Parallel()
	none, two := 0, 2
	f := Fleet{Name: "acme", Read: true, Running: 3, Runs: []AtWork{{Agent: "hub"}, {Agent: "web"}, {Agent: "e2e"}}}
	for want, work := range map[string][]Work{
		"stands 3 down":                                  nil,
		"stands 3 down; none has unsaved work":           {{Agent: "hub", Dirty: &none, Unpushed: &none}, {Agent: "web", Dirty: &none, Unpushed: &none}, {Agent: "e2e", Dirty: &none, Unpushed: &none}},
		"stands 3 down; the work of 1 was not read":      {{Agent: "hub", Dirty: &none, Unpushed: &none}, {Agent: "web", Dirty: nil, Unpushed: nil}, {Agent: "e2e", Dirty: &none, Unpushed: &none}},
		"stands 3 down; the work of 2 was not read":      {{Agent: "hub", Dirty: &none, Unpushed: nil}, {Agent: "web", Dirty: &none, Unpushed: &none, Down: true}, {Agent: "e2e", Dirty: &none, Unpushed: &none}},
		"stands 2 down; 1 has unsaved work and stays up": {{Agent: "hub", Dirty: &none, Unpushed: &two}, {Agent: "web", Dirty: nil, Unpushed: nil}, {Agent: "e2e", Dirty: &none, Unpushed: &none}},
		"stands 1 down; 2 have unsaved work and stay up": {{Agent: "hub", Dirty: &none, Unpushed: &two}, {Agent: "web", Dirty: &two, Unpushed: nil}, {Agent: "e2e", Dirty: &none, Unpushed: &none}},
	} {
		m := New(pageLook()).Saving(allClean)
		m.work.fleet = "acme"
		m.hasWork("acme", work)
		if got := m.stopSays(f); got != want {
			t.Errorf("the row says %q, want %q", got, want)
		}
	}
}

// A stop says that work was clean, or pushed, only of a reading made once the
// agent was down, and pushed only where that was read.
//
// What it costs when this fails: a person ends the day on the word that all is
// pushed, and a commit made after the reading is on this computer alone (R5).
func TestAStopSaysOnlyWhatWasReadOnceDown(t *testing.T) {
	t.Parallel()
	none, one := 0, 1
	hub := Work{Agent: "hub", Dirty: &none, Unpushed: &none, Down: true}
	s := &fleetStop{fleet: "acme", ran: []string{"hub", "web"}, agents: []AgentDid{{Agent: "hub", Result: AgentDown}, {Agent: "web", Result: AgentDown}, {Agent: "old", Result: AgentDown}}}
	for name, c := range map[string]struct {
		web  Work
		row  string
		says string
	}{
		"saved":                   {Work{Agent: "web", Dirty: &none, Unpushed: &none, Down: true}, "clean, pushed", allSaved},
		"its push unread":         {Work{Agent: "web", Dirty: &none, Down: true}, "clean", allCommitted},
		"read while it ran":       {Work{Agent: "web", Dirty: &none, Unpushed: &none}, "stood down", ""},
		"unread":                  {Work{Agent: "web", Down: true}, "stood down", ""},
		"a commit not pushed":     {Work{Agent: "web", Dirty: &none, Unpushed: &one, Down: true}, "stood down", ""},
		"a file changed":          {Work{Agent: "web", Dirty: &one, Down: true}, "stood down", ""},
		"its changed files alone": {Work{Agent: "web", Unpushed: &none, Down: true}, "stood down", ""},
	} {
		m := New(pageLook())
		m.work.fleet = "acme"
		m.hasWork("acme", []Work{hub, c.web})
		if got := m.work.of["web"].says(); got != c.row {
			t.Errorf("%s: the row says %q, want %q", name, got, c.row)
		}
		if got := m.leftBy(s, allSaved, allCommitted); got != c.says {
			t.Errorf("%s: the end says %q, want %q", name, got, c.says)
		}
	}
}

// The work of a fleet's agents is read again while it is on show, one read at a
// time, and an answer asked for before another fleet was on show is dropped. A
// read that fails leaves nobody said to be saved, and one that stood down is
// read once more as it was left.
//
// What it costs when this fails: the Stop row says that none has unsaved work
// from a reading an hour old, and an agent has edited since.
func TestAFleetsWorkIsReadAgain(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	f := &w.Fleets[0]
	f.Runs, f.Running = []AtWork{{Agent: "hub", State: "working"}, {Agent: "web", State: "idle"}}, 2
	none := 0
	saved := []Work{{Agent: "hub", Dirty: &none, Unpushed: &none}, {Agent: "web", Dirty: &none, Unpushed: &none}}
	m := pageApp(t, w).OpenHere().Showing(w).Saving(func(context.Context, string) []Work { return saved })
	m.Reading(t.Context(), func(context.Context, bool) World { return w })
	reads := func(why string, want bool) (msg workMsg) {
		t.Helper()
		cmd := m.readWork()
		if (cmd != nil) != want {
			t.Fatalf("%s: it is read %v, want %v", why, cmd != nil, want)
		}
		if cmd != nil {
			msg, _ = cmd().(workMsg)
		}
		return msg
	}
	later := func(d time.Duration) { m.world.At = m.world.At.Add(d) }
	row := func() string { g, _ := m.world.find("acme"); return m.stopSays(g) }

	first := reads("as the overview opens", true)
	later(time.Hour)
	m.world.Fleets[0].Runs[1].State = "working"
	reads("while the first read runs", false)
	m.seeWork(first)
	m.seeWork(reads("once a state changed", true))
	reads("at once again", false)
	if got := row(); got != "stands 2 down; none has unsaved work" {
		t.Errorf("the row says %q", got)
	}
	later(workEvery)
	saved = nil
	m.seeWork(reads("a while after, with no state changed", true))
	if got := row(); got != "stands 2 down" {
		t.Errorf("a read that failed leaves the row saying %q", got)
	}

	saved = []Work{{Agent: "hub", Dirty: &none, Unpushed: &none}}
	later(workEvery)
	old := reads("again", true)
	m.work = workRead{fleet: "shop", seq: m.work.seq + 1} // another fleet was on show meanwhile
	reads("back on the first", true)
	if m.seeWork(old); len(m.work.of) != 0 || !m.work.busy {
		t.Errorf("an answer from before is taken: %+v", m.work)
	}
	m.hasWork("acme", saved)

	m.standsDown = fleetStop{fleet: "acme", ran: []string{"hub"}}
	m.world.Fleets[0].Runs, m.world.Fleets[0].Running = nil, 0
	saved = []Work{{Agent: "hub", Dirty: &none, Unpushed: &none, Down: true}}
	m.seeWork(reads("once hub is down", true))
	later(time.Hour)
	reads("once hub was read down", false)
	if got := m.work.of["hub"].says(); got != workSaved {
		t.Errorf("hub is said to be %q", got)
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
