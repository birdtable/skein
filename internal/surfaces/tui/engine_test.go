package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// downAcme is acme's overview with the Engine down until h has run a command,
// acting through h.
func downAcme(t *testing.T, h *recordingHand) *Model {
	t.Helper()
	w := threeNeeds()
	w.Engine, w.EngineEnded = EngineDown, "A command stopped it at 11:45."
	return New(widgets.Look{Plain: true}).OpenHere().Reading(t.Context(), func(context.Context, bool) World {
		if h.up && len(h.ran) > 0 {
			return threeNeeds()
		}
		return w
	}).Showing(w).Acting(h)
}

// With the Engine down the overview's first row starts it, selected, above
// what needs you: it says what is stopped and the exact command, ↵ runs that
// once, and the panel says how it ended.
//
// What it costs when this fails: every tool call of a running fleet is
// refused, and the one thing to do about it is not on the screen.
func TestTheOverviewStartsAnEngineThatIsDown(t *testing.T) {
	t.Parallel()
	h := &recordingHand{up: true, dids: []Did{{OK: true, Says: "the Engine is up: 3 fleets resumed"}}}
	m := downAcme(t, h)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24).Frame
	uitest.Golden(t, "engine-down-80", f)
	for _, want := range []string{"▌› Start the Engine", "The Engine is down. A command stopped it at 11:45.", "$ skein engine start", "↵  start"} {
		if !strings.Contains(f, want) {
			t.Errorf("the overview lacks %q:\n%s", want, f)
		}
	}
	if start, needs := strings.Index(f, "Start the Engine"), strings.Index(f, needsHead); needs < start {
		t.Errorf("the Engine's start is not the first row:\n%s", f)
	}
	run := pressed(m)
	if run == nil || pressed(m) != nil {
		t.Fatal("↵ starts no Engine, or a second one while the first starts")
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "Starting the Engine…") {
		t.Errorf("the start under way is not said:\n%s", f)
	}
	m.Update(run())
	if !slices.Equal(h.ran, []string{"engine start"}) {
		t.Errorf("↵ ran %q", h.ran)
	}
	if f = m.View(); !strings.Contains(f, "Engine up in 0.0 s. 3 fleets resumed.") || strings.Contains(f, "The Engine is down") {
		t.Errorf("before the next reading the overview says both:\n%s", f)
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "Engine up in 0.0 s. 3 fleets resumed.") || strings.Contains(f, "Start the Engine") || !strings.Contains(f, "▌› hub") {
		t.Errorf("the Engine up again is not said, or its row stays:\n%s", f)
	}
}

// A start that fails gives its reason, and the row stays to try again. Moving
// down goes on to the needs, and a person's place there outlives a reading.
//
// What it costs when this fails: a person waits for an Engine that never came.
func TestAnEngineThatDidNotStartSaysWhy(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{Says: "the Engine did not answer within 10s"}}}
	m := downAcme(t, h)
	s := uitest.ModelScreen(m)
	m.Update(pressed(m)())
	f := uitest.Run(s, 80, 24).Frame
	if !strings.Contains(f, "The Engine didn't start: the Engine did not answer within 10s") || !strings.Contains(f, "▌› Try again") {
		t.Errorf("a failed start is not said, or can't be tried again:\n%s", f)
	}
	h = &recordingHand{dids: []Did{{Unsure: true, Says: "skein engine did not finish"}}}
	cut := downAcme(t, h)
	cut.Update(pressed(cut)())
	if f := uitest.Run(uitest.ModelScreen(cut), 80, 24).Frame; !strings.Contains(f, "can't tell yet whether the Engine started") || strings.Contains(f, "didn't start") {
		t.Errorf("a start that was cut off reads as none:\n%s", f)
	}
	w := threeNeeds()
	uitest.Run(s, 80, 24, "down", "down")
	if m.Showing(w); !strings.Contains(uitest.Run(s, 80, 24).Frame, "▌› builder-2") {
		t.Errorf("the Engine's row going moved the person's place:\n%s", uitest.Run(s, 80, 24).Frame)
	}
}

// Down with every agent read and none open, the Engine rests, which is no
// fault; with an agent nobody read, that is not said (R5). With no hand the
// command shows and ↵ runs nothing.
//
// What it costs when this fails: a computer at rest looks broken, or one whose
// agents could not be read looks at rest.
func TestAnEngineAtRestIsNoFault(t *testing.T) {
	t.Parallel()
	w := fourFleets()
	w.Engine = EngineDown
	for i := range w.Fleets {
		w.Fleets[i].Running = 0
	}
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(w)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
	fleets := uitest.Run(uitest.ModelScreen(m), 80, 24, "esc").Frame
	if strings.Contains(f, "Engine") || strings.Count(fleets, "Engine") != 1 || !strings.Contains(fleets, "Engine at rest") {
		t.Errorf("an Engine at rest is told as a fault:\n%s\n%s", f, fleets)
	}
	m.openFleet("acme")
	w.Fleets[2].Unread = 1
	m.Showing(w)
	if f = uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; !strings.Contains(f, "Start the Engine") || !strings.Contains(f, "skein can't tell whether an agent is still open.") {
		t.Errorf("with an agent nobody read the Engine is said to rest:\n%s", f)
	}
}

// Fleets, where the app opens, has the same first row, and ↵ on it starts the
// Engine where fleets are unread for want of it too; the fleets stay a key
// below it, and the selection stays on its fleet as the row goes.
//
// What it costs when this fails: the screen a person opens on says what is
// refused and not the way out, or ↵ on a fleet starts the Engine.
func TestFleetsStartsAnEngineThatIsDown(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is up"}}}
	for _, w := range []World{fourFleets(), {Counted: true, Unread: "no Engine"}} {
		w.Engine = EngineDown
		m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return w }).Showing(w).Acting(h)
		f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
		if !strings.Contains(f, "▌› Start the Engine") || !strings.Contains(f, "$ skein engine start") {
			t.Errorf("Fleets does not start the Engine:\n%s", f)
		}
		if pressed(m) == nil {
			t.Error("↵ on Fleets' first row starts no Engine")
		}
	}
	w := fourFleets()
	w.Engine = EngineDown
	m := New(widgets.Look{Plain: true}).Showing(w).Acting(h)
	s := uitest.ModelScreen(m)
	if f := uitest.Run(s, 80, 24, "down").Frame; !strings.Contains(f, "▌› acme") {
		t.Errorf("the first fleet is not under the Engine's row:\n%s", f)
	}
	if f := uitest.Run(s, 80, 24, "enter", "esc").Frame; !strings.Contains(f, "▌› acme") {
		t.Errorf("back from acme is not on acme:\n%s", f)
	}
	w.Engine = EngineUp
	if m.Showing(w); !strings.Contains(uitest.Run(s, 80, 24).Frame, "▌› acme") {
		t.Error("the Engine's row going moved the selection off acme")
	}
}

// How long the Engine was down is said by the clock, with its day over
// midnight, and not at all where nobody knows when it stopped.
//
// What it costs when this fails: a person looks for refused work in the wrong
// hours, or reads an invented time.
func TestHowLongTheEngineWasDown(t *testing.T) {
	t.Parallel()
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local) }
	for _, c := range []struct {
		from, to time.Time
		want     string
	}{
		{at(22, 11, 45), at(22, 12, 11), "It was down 11:45–12:11."},
		{at(21, 23, 10), at(22, 8, 2), "It was down from 21 Dec 23:10 to 08:02."},
		{time.Time{}, at(22, 8, 2), ""},
		{at(22, 12, 11), at(22, 11, 45), ""},
	} {
		if got := wasDown(c.from, c.to); got != c.want {
			t.Errorf("down from %v to %v says %q, want %q", c.from, c.to, got, c.want)
		}
	}
}

// This computer alone says that the Engine isn't running: at rest, that
// nothing needs it, only where it stopped by itself; with agents open, that
// their tool calls are refused, and its page starts it.
//
// What it costs when this fails: a normal morning reads as a fault, or the
// page about the Engine is the one with no way to start it.
func TestThisComputerSaysTheEngineIsNotRunning(t *testing.T) {
	t.Parallel()
	rest := fourFleets()
	rest.Engine, rest.EngineEnded, rest.EngineRested = EngineDown, "It stopped by itself at 11:45, after 5 minutes with nothing to do.", true
	for i := range rest.Fleets {
		rest.Fleets[i].Running = 0
	}
	stopped, open := rest, fourFleets()
	stopped.EngineRested, stopped.EngineEnded = false, "A command stopped it at 11:45."
	open.Engine = EngineDown
	for _, c := range []struct {
		w     World
		row   string
		page  []string
		start bool
	}{
		{rest, "not running · nothing needs it now", []string{"Resting: nothing needs it. Starting an agent starts it.", "It stopped by itself at 11:45", "Start at login"}, false},
		{stopped, "not running · no agent is open", []string{"Whether a start waits is unread", "A command stopped it at 11:45."}, false},
		{open, "down · 10 agents' tool calls are refused", []string{"▌› Start the Engine", "$ skein engine start", "↵  start"}, true},
	} {
		h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is up"}}}
		m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return c.w }).Showing(c.w).Acting(h).
			ReadingMac(func(context.Context) []MacRow {
				return []MacRow{{Name: "Engine", Down: true, Page: &MacPage{Lines: []MacLine{{Text: "Start at login   off"}}}}}
			})
		s := uitest.ModelScreen(m)
		has(t, uitest.Run(s, 80, 24, "m").Frame, c.row)
		f := uitest.Run(s, 80, 24, "enter").Frame
		has(t, f, c.page...)
		run := pressed(m)
		if (run != nil) != c.start || strings.Contains(f, "Start the Engine") != c.start {
			t.Errorf("%s: ↵ starts the Engine %v, want %v:\n%s", c.row, run != nil, c.start, f)
		}
		if run != nil {
			m.Update(run())
			has(t, m.View(), "Engine up in 0.0 s.")
		}
	}
}
