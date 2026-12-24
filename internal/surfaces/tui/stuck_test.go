package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// stuckAcme is four fleets, acme with 3 agents queued and skein having stopped
// starting them after its fleet's part of the Engine ended ends times.
func stuckAcme(ends int) World {
	w := fourFleets()
	for i := range w.Fleets {
		if w.Fleets[i].Name == "acme" {
			w.Fleets[i].Here, w.Fleets[i].Read = true, true
			w.Fleets[i].Queued, w.Fleets[i].Keeps, w.Fleets[i].Ends = 3, KeepsStopped, ends
		}
	}
	return w
}

// stoppedAcme is stuckAcme with none of acme's agents left running.
func stoppedAcme(ends int) World {
	w := stuckAcme(ends)
	for i := range w.Fleets {
		if w.Fleets[i].Name == "acme" {
			w.Fleets[i].Running, w.Fleets[i].Off = 0, 25
		}
	}
	return w
}

// Where skein has stopped starting a fleet's queued agents and none runs, its
// overview says so first, with how many times it ended, and the row that starts
// the fleet is selected. ↵ runs that once, and the panel says how it ended. The
// row touches this fleet alone.
//
// What it costs when this fails: agents stay queued for good while the app
// says they start by themselves, or ↵ restarts the Engine under every fleet
// where a fleet start would do.
func TestTheOverviewStartsAFleetSkeinStoppedStarting(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is up again"}, {Says: "no answer in 10 s"}}}
	w := stoppedAcme(5)
	first := fourFleets() // the app opens before the counts are read
	first.Counted = false
	first.Fleets = slices.Clone(first.Fleets)
	for i := range first.Fleets {
		first.Fleets[i].Here = first.Fleets[i].Name == "acme"
	}
	started := func(works bool) *Model {
		h.up = works
		return New(widgets.Look{Plain: true}).OpenHere().Reading(t.Context(), func(context.Context, bool) World {
			if h.up && len(h.ran) > 0 {
				kept := stuckAcme(0)
				kept.Fleets = slices.Clone(kept.Fleets)
				for i := range kept.Fleets {
					kept.Fleets[i].Keeps = KeepsYes
				}
				return kept
			}
			return w
		}).Showing(first).Showing(w).Acting(h)
	}
	m := started(true)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24).Frame
	uitest.Golden(t, "stuck-80", f)
	for _, want := range []string{"Queued agents won't start by themselves: acme's queue stopped", "ended 5 times.", "▌› Start acme", "$ skein fleet start", "↵  start"} {
		if !strings.Contains(f, want) {
			t.Errorf("the overview lacks %q:\n%s", want, f)
		}
	}
	run := pressed(m)
	if run == nil || pressed(m) != nil {
		t.Fatal("↵ starts nothing, or a second start while the first runs")
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "Starting acme…") {
		t.Errorf("the start under way is not said:\n%s", f)
	}
	m.Update(answered(run))
	if !slices.Equal(h.ran, []string{"fleet start"}) {
		t.Errorf("↵ ran %q", h.ran)
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "The Engine is up again.") || strings.Contains(f, "Start acme") {
		t.Errorf("a start that worked is not said, or is offered again before the fleet is read:\n%s", f)
	}
	m = started(false)
	m.Update(answered(pressed(m)))
	if f = uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; !strings.Contains(f, "acme didn't start: no answer in 10 s") || !strings.Contains(f, "▌› Start acme") {
		t.Errorf("a start that failed is not said by the fleet's name, or can't be tried again:\n%s", f)
	}
}

// With some of its agents running, the row is there only while agents are queued
// and skein starts none. With no agent queued, a fleet it keeps, or one unread, the overview
// has no such row, and an unread one is never said to start by itself (R5).
//
// What it costs when this fails: a healthy fleet offers a start it does not
// need, or an unread state is told as a good one.
func TestAFleetThatStartsItsAgentsOffersNoStart(t *testing.T) {
	t.Parallel()
	draw := func(change func(*Fleet), look func(*World)) string {
		w := stuckAcme(1)
		for i := range w.Fleets {
			if w.Fleets[i].Name == "acme" {
				change(&w.Fleets[i])
			}
		}
		look(&w)
		return uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 80, 24).Frame
	}
	same := func(*World) {}
	if f := draw(func(*Fleet) {}, same); !strings.Contains(f, "ended once.") {
		t.Errorf("one end is not said as once:\n%s", f)
	}
	for name, c := range map[string]struct {
		change func(*Fleet)
		look   func(*World)
		want   string
	}{
		"kept":        {func(f *Fleet) { f.Keeps = KeepsYes }, same, "Not running 3 …   3 queued"},
		"unread":      {func(f *Fleet) { f.Keeps = KeepsUnread }, same, "by itself is unread"},
		"Engine down": {func(*Fleet) {}, func(w *World) { w.Engine = EngineDown }, "Start the Engine"},
	} {
		f := draw(c.change, c.look)
		if strings.Contains(f, "Start acme") || strings.Contains(f, "won't start by themselves") || !strings.Contains(f, c.want) {
			t.Errorf("%s: the overview offers the fleet's start, or lacks %q:\n%s", name, c.want, f)
		}
	}
}

// A fleet skein was never told to start, with agents queued, and one with
// nothing running each open on the row that starts them, by the one command
// that does it, with --fleet outside the fleet's folder. A fleet with an
// agent unread is not said to run none (R5).
//
// What it costs when this fails: queued agents wait on a fleet nothing starts,
// or the next thing to do in a stopped fleet is not the one selected.
func TestTheOverviewStartsAWholeFleet(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, line string
		change     func(*Fleet)
		want       string
	}{
		{"never handed over", "fleet start", func(f *Fleet) { f.Queued, f.Keeps = 3, KeepsNot }, "From then on skein starts them by itself."},
		{"nothing runs", "fleet start", func(f *Fleet) { f.Running, f.Off = 0, 28 }, "None of acme's 28 agents is running."},
		{"nothing runs, from elsewhere", "fleet start --fleet acme", func(f *Fleet) { f.Running, f.Off, f.Here = 0, 28, false }, "None of acme's 28 agents is running."},
		{"some run", "", func(f *Fleet) { f.Queued, f.Keeps = 3, KeepsYes }, "Not running 3 …   3 queued"},
		{"one unread", "", func(f *Fleet) { f.Running, f.Unread = 0, 1 }, "Start one agent …"},
	} {
		h := &recordingHand{dids: []Did{{OK: true, Says: "started 3"}}}
		w := fourFleets()
		at := slices.IndexFunc(w.Fleets, func(f Fleet) bool { return f.Name == "acme" })
		c.change(&w.Fleets[at])
		m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return w }).Showing(w).Acting(h)
		m.openFleet("acme")
		f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
		if strings.Contains(f, "won't start by themselves: skein was never") || strings.Contains(f, "acme is running.") {
			t.Errorf("%s: the overview says more than its rows do:\n%s", c.name, f)
		}
		if !strings.Contains(f, c.want) || strings.Contains(f, "▌› Start acme") != (c.line != "") {
			t.Errorf("%s: the overview lacks %q, or selects acme's start where it should not:\n%s", c.name, c.want, f)
		}
		if c.line == "" {
			continue
		}
		if typed := "$ skein " + strings.Replace(c.line, "--fleet ", "", 1); !strings.Contains(f, typed) {
			t.Errorf("%s: the key bar does not show %q:\n%s", c.name, typed, f)
		}
		m.Update(answered(pressed(m)))
		if !slices.Equal(h.ran, []string{c.line}) {
			t.Errorf("%s: ↵ ran %q, want %q", c.name, h.ran, c.line)
		}
	}
}

// A fleet's start that started its agents says the fleet is running, not the
// command's count of what that run started, and takes it back once another
// count of running agents is read.
//
// What it costs when this fails: "Started 1; the roster runs." after a start
// that worked, still shown once the agent is gone.
func TestAStartedFleetIsSaidToRunUntilTheCountMoves(t *testing.T) {
	t.Parallel()
	world := func(running int) World {
		return World{Counted: true, Engine: EngineUp, Fleets: []Fleet{{Name: "acme", Here: true, Read: true, Agents: 1, Running: running}}}
	}
	m := New(widgets.Look{Plain: true}).Showing(world(0))
	m.screen, m.fleet = ScreenFleet, "acme"
	m.startedFleet(engineMsg{of: "acme", did: Did{OK: true, Says: "started 1; the roster runs"}})
	for _, running := range []int{0, 1, 1} {
		m.see(world(running))
		if m.engine.told != "acme is running." {
			t.Fatalf("with %d running it says %q", running, m.engine.told)
		}
	}
	if m.see(world(0)); m.engine.told != "" {
		t.Errorf("once the agent is gone it still says %q", m.engine.told)
	}
}

// Where all that is left of a fleet is paused, the row says its start starts
// none of them and what does, and the app says what the command said: with
// none started, never that the fleet is running.
//
// What it costs when this fails: a person starts a paused fleet, is told it
// runs, and every agent is still off.
func TestAPausedFleetIsNotSaidToStartOrRun(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		paused       int
		says, want   string
		row, running bool
	}{
		{"none started", 3, "nothing was started: 3 agents are paused; skein agent start NAME starts one", "Nothing was started: 3 agents are paused; skein agent start NAME starts one.", true, false},
		{"some paused, some started", 0, "started 1; 2 agents are paused; skein agent start NAME starts one", "Started 1; 2 agents are paused; skein agent start NAME starts one.", false, false},
		{"none paused", 0, "started 3; the roster runs", "acme is running.", false, true},
	} {
		w := World{Counted: true, Engine: EngineUp, Fleets: []Fleet{{Name: "acme", Here: true, Read: true, Agents: 3, Off: 3, OnlyPaused: c.paused}}}
		h := &recordingHand{dids: []Did{{OK: true, Says: c.says}}}
		m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return w }).Showing(w).Acting(h)
		m.openFleet("acme")
		f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
		if row := strings.Contains(f, "▌› Start acme, which starts no paused agent") && strings.Contains(f, "3 agents are paused. skein agent start NAME starts one."); row != c.row || !strings.Contains(f, "▌› Start acme") {
			t.Errorf("%s: the row says it starts none is %v:\n%s", c.name, row, f)
		}
		m.Update(answered(pressed(m)))
		if m.engine.told != c.want || strings.Contains(m.engine.told, "is running") != c.running {
			t.Errorf("%s: the app says %q, not %q", c.name, m.engine.told, c.want)
		}
	}
}
