package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// downAcme is acme's overview with the Engine down until h has run a command,
// acting through h.
func downAcme(t *testing.T, h *recordingHand) *Model {
	t.Helper()
	w := threeNeeds()
	w.Engine = EngineDown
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
	for _, want := range []string{"The Engine is down. 10 agents are still open", "▌› Start the Engine", "$ skein engine start --apply", "↵  start"} {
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
	if !slices.Equal(h.ran, []string{"engine start --apply"}) {
		t.Errorf("↵ ran %q", h.ran)
	}
	if f = m.View(); !strings.Contains(f, "Engine up in 0.0 s: 3 fleets resumed.") || strings.Contains(f, "The Engine is down") {
		t.Errorf("before the next reading the overview says both:\n%s", f)
	}
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "Engine up in 0.0 s: 3 fleets resumed.") || strings.Contains(f, "Start the Engine") || !strings.Contains(f, "▌› hub") {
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
	if !strings.Contains(f, "The Engine didn't start: the Engine did not answer within 10s") || !strings.Contains(f, "▌› Start the Engine") {
		t.Errorf("a failed start is not said, or can't be tried again:\n%s", f)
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
	if !strings.Contains(f, "That is how it rests.") || !strings.Contains(f, "$ skein engine start --apply") || strings.Contains(f, "↵") {
		t.Errorf("an Engine at rest reads as a fault, or ↵ is offered with no hand:\n%s", f)
	}
	if pressed(m) != nil {
		t.Error("↵ with no hand starts the Engine")
	}
	w.Fleets[2].Unread = 1
	m.Showing(w)
	if f = uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; strings.Contains(f, "rests") {
		t.Errorf("with an agent nobody read the Engine is said to rest:\n%s", f)
	}
}
