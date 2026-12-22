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

// Where skein has stopped starting a fleet's queued agents, its overview says
// so first, with how many times it ended, and the row that starts the fleet is
// selected, with the exact command and that it touches every fleet. ↵ runs
// that once, and the panel says how it ended.
//
// What it costs when this fails: agents stay queued for good while the app
// says they start by themselves, or ↵ restarts the Engine under every fleet
// with nobody told.
func TestTheOverviewStartsAFleetSkeinStoppedStarting(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is up again"}, {Says: "no answer in 10 s"}}}
	w := stuckAcme(5)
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
	for _, want := range []string{"Queued agents won't start by themselves: this fleet's ended 5 times.", "▌› Start acme", "$ skein engine restart --apply", "of every fleet", "↵  start"} {
		if !strings.Contains(f, want) {
			t.Errorf("the overview lacks %q:\n%s", want, f)
		}
	}
	if strings.Contains(f, "start by themselves, nothing for you to do") {
		t.Errorf("the queued agents are also said to start by themselves:\n%s", f)
	}
	run := pressed(m)
	if run == nil || pressed(m) != nil {
		t.Fatal("↵ starts nothing, or a second start while the first runs")
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "Starting acme…") {
		t.Errorf("the start under way is not said:\n%s", f)
	}
	m.Update(run())
	if !slices.Equal(h.ran, []string{"engine restart --apply"}) {
		t.Errorf("↵ ran %q", h.ran)
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "The Engine is up again.") || strings.Contains(f, "Start acme") {
		t.Errorf("a start that worked is not said, or is offered again before the fleet is read:\n%s", f)
	}
	m = started(false)
	m.Update(pressed(m)())
	if f = uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; !strings.Contains(f, "acme didn't start: no answer in 10 s") || !strings.Contains(f, "▌› Start acme") {
		t.Errorf("a start that failed is not said by the fleet's name, or can't be tried again:\n%s", f)
	}
}

// The row is there only while agents are queued and skein has stopped starting
// them. With no agent queued, a fleet it keeps, or one unread, the overview
// has no such row, and an unread one is never said to start by itself (R5).
//
// What it costs when this fails: a healthy fleet offers a restart of the
// Engine, or an unread state is told as a good one.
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
	if f := draw(func(*Fleet) {}, same); !strings.Contains(f, "this fleet's ended once.") {
		t.Errorf("one end is not said as once:\n%s", f)
	}
	for name, c := range map[string]struct {
		change func(*Fleet)
		look   func(*World)
		want   string
	}{
		"none queued": {func(f *Fleet) { f.Queued = 0 }, same, ""},
		"kept":        {func(f *Fleet) { f.Keeps = KeepsYes }, same, "start by themselves, nothing for you to do"},
		"not handed":  {func(f *Fleet) { f.Keeps = KeepsNot }, same, "skein doesn't start this fleet's by itself"},
		"unread":      {func(f *Fleet) { f.Keeps = KeepsUnread }, same, "by itself is unread"},
		"Engine down": {func(*Fleet) {}, func(w *World) { w.Engine = EngineDown }, "Start the Engine"},
	} {
		f := draw(c.change, c.look)
		if strings.Contains(f, "Start acme") || strings.Contains(f, "won't start by themselves") || !strings.Contains(f, c.want) {
			t.Errorf("%s: the overview offers the fleet's start, or lacks %q:\n%s", name, c.want, f)
		}
	}
}
