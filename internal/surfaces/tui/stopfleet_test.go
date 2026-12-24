package tui

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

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

// hasWork answers the read of the work of the page's fleet that is under way.
func (m *Model) hasWork(work []Work) {
	m.seeWork(workMsg{fleet: "acme", seq: m.work.seq, work: work})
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
	m.hasWork(allClean(t.Context(), "acme"))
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
	m.hasWork(leftClean("e2e", "steward"))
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
	m.hasWork(leftClean())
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
	m.hasWork(leftClean())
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
		m.hasWork(work)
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
		m.hasWork([]Work{hub, c.web})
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
	m.hasWork(saved)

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
