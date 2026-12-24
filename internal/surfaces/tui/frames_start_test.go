package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/pageframe"

	"github.com/birdtable/go-console/uitest"
)

// pageRoster is the page's fleet as its Start screen reads it: six of 28 run
// under a cap of six, one went down, three leads have agents waiting for them,
// and the rest are off, on demand or queued.
func pageRoster() Roster {
	r := Roster{Fleet: "acme", Cap: 6, Read: true}
	day := pageWorld().At
	add := func(status Status, lead string, names ...string) {
		for _, n := range names {
			r.Members = append(r.Members, Member{Name: n, Lead: lead, Status: status})
		}
	}
	since := func(hour, minute int) {
		t := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, time.Local)
		r.Members[len(r.Members)-1].Ended = &t
	}
	add(StatusRunning, "", "hub")
	add(StatusRunning, "hub", "web-lead", "web-builder", "ops-designer", "e2e", "steward")
	add(StatusDown, "hub", "api-fixer-2")
	since(10, 2)
	add(StatusOff, "hub", "ops-lead")
	add(StatusOff, "ops-lead", "data-lead")
	add(StatusOff, "hub", "api-lead")
	add(StatusQueued, "api-lead", "api-fixer-1", "api-builder-1", "api-fixer-3")
	for i, n := range []string{"web-fixer-1", "web-fixer-2", "web-builder-2"} {
		add(StatusOff, "web-lead", n)
		since([]int{9, 9, 10}[i], []int{40, 52, 15}[i])
	}
	add(StatusOff, "data-lead", "data-fixer-1", "data-fixer-2")
	add(StatusQueued, "data-lead", "data-builder")
	for n := range strings.FieldsSeq("scribe-1 scribe-2 scribe-3 scribe-4 scribe-5 scribe-6 scribe-7 scribe-8 scribe-9") {
		r.Members = append(r.Members, Member{Name: n, Lead: "hub", Status: StatusOff, OnDemand: true})
	}
	return r
}

// quietPage is pageBusy with nobody needing a person and shop at rest, as the
// page draws a start: a running shop would have a tab.
func quietPage() World {
	w := pageBusy()
	w.Needs, w.Fleets[1] = nil, pageWorld().Fleets[1]
	w.Fleets[0].NeedsYou = 0
	return w
}

// pageStart is the app on the Start screen of the page's fleet at work, r its
// roster at each reading, acting through h.
func pageStart(t *testing.T, r *Roster, h Hand) *Model {
	t.Helper()
	w := quietPage()
	for _, a := range r.Members {
		w.Fleets[0].Names = append(w.Fleets[0].Names, a.Name)
	}
	m := pageApp(t, w).Acting(h).Picking(func(context.Context, string) Roster { return *r }).
		Opening(&oneAgent{read: AgentRead{Fleet: "acme", Name: "api-lead", Read: true, In: "Superset"}}).OpenHere().Showing(w)
	m.Update(m.openStart("acme")())
	return m
}

// Starting one agent is the agreed page's: who is not running, by why a person
// would pick them, with since when, and what the filter finds, the closest first.
//
// What it costs when this fails: a person can't tell the agent that fell from
// one that is off, or since when.
func TestStartingOneAgentIsThePages(t *testing.T) {
	t.Parallel()
	r := pageRoster()
	m := pageStart(t, &r, &enteringHand{})
	frame := pageDraws(m)
	uitest.Golden(t, "frame-4.1-80", frame)
	pageframe.Same(t, "4.1", frame)

	frame = pageDraws(m, "a", "p", "i")
	uitest.Golden(t, "frame-4.2-80", frame)
	pageframe.Same(t, "4.2", frame)
	has(t, pageDraws(m, "esc", "w", "e", "b", "-", "f"), "web-fixer-1", "off       since 09:40")

	// one that ended on another day says which, and a time not read is not guessed
	yesterday := r.Members[6].Ended.AddDate(0, 0, -1)
	r.Members[6].Ended = &yesterday
	r.Members[13].Ended = nil
	m.Update(m.openStart("acme")())
	has(t, pageDraws(m), "exited 9 Dec 10:02, not restarted", "web-fixer-1      off ")
}

// A start with no room is the agreed page's, and so is the start that a pause
// made room for: what each step came to, who follows, and what a person can do
// with the agent now.
//
// What it costs when this fails: an agent is paused and the person isn't told
// what for, or can't get into the session they started.
func TestAStartThatMakesRoomIsThePages(t *testing.T) {
	t.Parallel()
	r := pageRoster()
	now := pageWorld().At
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	h := &enteringHand{hold: Hold{
		Queues: true, At: now,
		Limits: []Limit{{Guard: spec.GuardCap, Of: "acme", Used: 6, Max: 6, Full: true}, {Guard: spec.GuardMachine, Used: 6, Max: 50}},
		Idle:   []Idle{{Name: "e2e", Since: ago(40 * time.Minute)}, {Name: "steward", Since: ago(2 * time.Hour)}},
	}, dids: []Did{{OK: true}, {OK: true, Agents: []AgentDid{{Agent: "api-lead", Result: AgentStarted}}}}}
	m := pageStart(t, &r, h)
	frame := pageDraws(m, "a", "p", "i", "enter")
	uitest.Golden(t, "frame-4.4-80", frame)
	pageframe.Same(t, "4.4", frame)
	has(t, pageDraws(m, "down", "down"), "› Queue it", "↵  queue", "$ skein agent start api-lead")
	pageDraws(m, "up", "up")

	pageDraws(m, "enter")
	if want := []string{"agent pause e2e", "agent start api-lead"}; !slices.Equal(h.ran, want) {
		t.Fatalf("↵ ran %q, want %q", h.ran, want)
	}
	frame = pageDraws(m)
	uitest.Golden(t, "frame-4.3-80", frame)
	pageframe.Same(t, "4.3", frame)

	// its team opens the tree on it, and Stop is said on its own screen
	pageDraws(m, "down")
	pressed(m)
	if m.Screen() != ScreenAgents || m.agents.sel != "api-lead" {
		t.Errorf("Its team opens screen %d on %q", m.Screen(), m.agents.sel)
	}
}

// An agent that went down is counted in its lead's team, and once the lead is
// at its prompt the start is said as done.
//
// What it costs when this fails: a team reads as whole with one of it down, or a
// start that is over reads as one under way.
func TestAStartedLeadsTeamIsCountedWhole(t *testing.T) {
	t.Parallel()
	r := pageRoster()
	r.Members[6].Lead = "api-lead"
	h := &enteringHand{hold: Hold{Starts: true, Resumes: true}, dids: []Did{{OK: true}, {OK: true, Says: "stood down"}}}
	m := pageStart(t, &r, h)
	has(t, pageDraws(m, "a", "p", "i", "enter"), "◐ Starting api-lead, with its last conversation.", "5: 1 starting, 3 waiting, 1 down")

	w := quietPage()
	w.Fleets[0].Names = []string{"api-lead"}
	w.Fleets[0].Runs = append(w.Fleets[0].Runs, AtWork{Agent: "api-lead", State: "idle"})
	m.Reading(t.Context(), func(context.Context, bool) World { return w }).Showing(w)
	has(t, pageDraws(m), "─ running ─", "✓ Started api-lead, with its last conversation.", "5: 1 running, 3 waiting, 1 down")

	frame := pageDraws(m, "down", "down", "enter")
	if last := h.ran[len(h.ran)-1]; m.Screen() != ScreenAgent || last != "agent stop api-lead" {
		t.Errorf("Stop ran %q and opens screen %d", last, m.Screen())
	}
	has(t, frame, "╭─ api-lead ─", "stood down")
}

// Queue it says that the start is made by itself only where skein starts the
// fleet's queue.
//
// What it costs when this fails: a person queues an agent and waits for a start
// that nothing makes.
func TestQueueItSaysWhoStartsIt(t *testing.T) {
	t.Parallel()
	for keeps, want := range map[Keeps]string{
		KeepsYes: "starts by itself when room frees", KeepsNot: "waits: skein doesn't start acme's queue", KeepsStopped: "waits: skein stopped starting acme's queue",
	} {
		m := &Model{run: starting{fleet: "acme", agent: "hub", hold: fullCap()}, world: World{Fleets: []Fleet{{Name: "acme", Keeps: keeps}}}}
		if got := m.queueSays(); got != want {
			t.Errorf("%v: %q, want %q", keeps, got, want)
		}
	}
}
