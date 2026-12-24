package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// openWorld is acme and shop with those many agents open, the Engine up.
func openWorld(acme, shop int) *World {
	return &World{Engine: EngineUp, Counted: true, Fleets: []Fleet{
		{Name: "acme", Agents: 8, Running: acme, Read: true},
		{Name: "shop", Agents: 3, Running: shop, Read: true},
	}}
}

// stopModel is the app on the Engine's page, reading what w holds then, and
// acting through h.
func stopModel(t *testing.T, h Hand, w *World) (*Model, uitest.Screen) {
	t.Helper()
	m := New(widgets.Look{Plain: true}).
		Reading(t.Context(), func(context.Context, bool) World { return *w }).
		ReadingMac(func(context.Context) []MacRow {
			return []MacRow{{Name: "Engine", Text: "running since 09:02", Page: &MacPage{Edge: "running since 09:02", Typed: "skein engine", Lines: []MacLine{
				{Text: "Started          by a command"}, {}, {Text: "Stop             ", Stop: true},
			}}}}
		}).Showing(*w)
	if h != nil {
		m.Acting(h)
	}
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "m", "enter")
	return m, s
}

// has fails for each of want that f lacks.
func has(t *testing.T, f string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(f, w) {
			t.Errorf("the screen lacks %q:\n%s", w, f)
		}
	}
}

// With agents open the Engine's stop is refused with their count, keeping it
// running selected; the other row stops it only after "stop 6" is typed, where
// each fleet's share of them is said, and what runs is the command shown.
//
// What it costs when this fails: ↵ twice on This computer leaves six agents
// with every tool call refused, or a person can't stop the Engine at all.
func TestStoppingTheEngineAsksByTypingTheCount(t *testing.T) {
	t.Parallel()
	h := &recordingHand{can: Pausable{N: 6}, dids: []Did{{OK: true, Says: "the Engine is stopped until skein engine start"}}}
	m, s := stopModel(t, h, openWorld(4, 2))
	has(t, m.View(), "▌› Stop             asks first", "↵  stop")
	f := uitest.Run(s, 80, 24, "enter").Frame
	uitest.Golden(t, "engine-stop-80", f)
	has(t, f, "The Engine keeps 6 running agents.", "▌› Keep it running", "Stop the Engine and its 6 agents …", "↵  open", "$ skein engine stop --pause-first")
	if f = uitest.Run(s, 80, 24, "enter").Frame; m.Screen() != ScreenMac || !strings.Contains(f, "This computer › Engine") || len(h.ran) != 0 {
		t.Fatalf("↵ on Keep it running does not go back with nothing run, ran %q:\n%s", h.ran, f)
	}
	f = uitest.Run(s, 80, 24, "enter", "down", "enter", "s", "t", "o", "p", "enter").Frame
	uitest.Golden(t, "engine-stop-typed-80", f)
	has(t, f, "4 in acme and 2 in shop", "Type stop 6 to go on: stop▏", "$ skein engine stop --pause-first")
	if len(h.ran) != 0 {
		t.Fatalf("half the words ran %q", h.ran)
	}
	f = uitest.Run(s, 80, 24, "space", "6", "enter").Frame
	has(t, f, "6 agents are paused and the Engine is stopped.", "They stay paused when it is up again.", "Starting a fleet brings back the", "ones this stop paused.")
	if want := []string{"engine stop --pause-first"}; !slices.Equal(h.ran, want) {
		t.Errorf("it ran %q, not %q", h.ran, want)
	}
}

// With no agent open the stop asks nothing and pauses nobody.
//
// What it costs when this fails: a person types a count of 0, or a stop that
// needs no pause is refused.
func TestStoppingTheEngineWithNothingOpenAsksNothing(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is stopped until skein engine start"}}}
	m, s := stopModel(t, h, openWorld(0, 0))
	has(t, m.View(), "nothing runs, so nothing is lost")
	f := uitest.Run(s, 80, 24, "enter").Frame
	has(t, f, "The Engine is stopped. The next command that needs it starts it.")
	if strings.Contains(f, "paused") || !slices.Equal(h.ran, []string{"engine stop"}) {
		t.Errorf("it ran %q:\n%s", h.ran, f)
	}
	if uitest.Run(s, 80, 24, "esc"); m.Screen() != ScreenMac || m.macPage != "" {
		t.Error("esc does not go to This computer's rows once the Engine is stopped")
	}
}

// What runs is read again before the Engine stops: a count that changed since
// it was shown is asked again, a fleet or an agent nobody read stops nothing,
// and neither does an agent the stop would leave open.
//
// What it costs when this fails: an agent that started a second ago, or one
// skein could not read or can't pause, loses every tool call with nobody told.
func TestTheEngineIsNotStoppedOnAnOldOrUnreadCount(t *testing.T) {
	t.Parallel()
	unreadFleet, unreadAgent := openWorld(4, 0), openWorld(4, 2)
	unreadFleet.Fleets[1].Read, unreadFleet.Fleets[1].Why = false, "its database is locked"
	unreadAgent.Fleets[0].Unread = 1
	stop, typed := []string{"enter"}, []string{"enter", "down", "enter", "s", "t", "o", "p", "space", "6"}
	for _, c := range []struct {
		name  string
		can   Pausable
		first *World
		keys  []string
		then  *World // what runs once keys were pressed, before one more ↵
		want  []string
	}{
		{"changed", Pausable{N: 6}, openWorld(4, 2), typed, openWorld(5, 0), []string{"What runs changed, so nothing was stopped: now 5 agents are open.", "Type stop 5 to go on"}},
		{"unread fleet", Pausable{N: 4}, unreadFleet, stop, nil, []string{"The Engine wasn't stopped: what runs in shop couldn't be read: its"}},
		{"unread agent", Pausable{N: 6}, unreadAgent, stop, nil, []string{"what 1 of acme's agents does couldn't be read"}},
		{"unread at the end", Pausable{N: 6}, openWorld(4, 2), typed, unreadFleet, []string{"The Engine wasn't stopped: what runs in shop"}},
		{"not all held", Pausable{N: 4}, openWorld(4, 2), []string{"enter", "down", "down"}, nil, []string{"skein can't pause 2 of them", "▌› Keep it running"}},
		{"not all held, by name", Pausable{N: 3, Left: []OpenAgent{{"web-3", "acme"}, {"web-4", "acme"}, {"ops-1", "shop"}}}, openWorld(4, 2), []string{"enter", "down", "down"}, nil, []string{"skein can't pause web-3 and web-4", "in acme, ops-1 in shop.", "▌› Keep it running"}},
		{"one is working", Pausable{Why: "web-1 is left running: it is working"}, openWorld(4, 2), stop, nil, []string{"for a stop now: web-1 is left running"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := &recordingHand{can: c.can}
			w := *c.first
			_, s := stopModel(t, h, &w)
			f := uitest.Run(s, 80, 24, c.keys...).Frame
			if c.then != nil {
				w, h.can.N = *c.then, c.then.open()
				f = uitest.Run(s, 80, 24, "enter").Frame
			}
			has(t, f, c.want...)
			if c.can.N != 6 && strings.Contains(f, "Stop the Engine and its") {
				t.Errorf("a stop that can't pause them all is offered:\n%s", f)
			}
			if len(h.ran) != 0 {
				t.Errorf("it ran %q", h.ran)
			}
		})
	}
}

// A stop left while what runs is being read stops nothing when the reading
// comes back, and one whose command runs is not left before its end is said.
//
// What it costs when this fails: esc is pressed and the Engine stops anyway,
// or it stops with agents paused and no screen says so.
func TestAStopLeftBeforeItRanStopsNothing(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{Says: "the Engine was not stopped: web-2 was not paused; the agents paused before it stay paused"}}}
	m, _ := stopModel(t, h, openWorld(0, 0))
	read := pressed(m)
	m.leaveStop()
	if cmd := m.Update(read()); cmd != nil || m.Screen() != ScreenMac || m.stop.doing {
		t.Error("a stop that was left goes on")
	}
	run := m.Update(pressed(m)())
	if run == nil || m.leaveStop() != nil || m.Screen() != ScreenStop {
		t.Fatal("a stop under way can be left")
	}
	m.Update(run())
	has(t, m.View(), "The Engine wasn't stopped: web-2 was not paused")

	h = &recordingHand{can: Pausable{N: 6}, dids: []Did{{Says: "the Engine was not stopped: after the pause, acme's late runs"}}}
	_, s := stopModel(t, h, openWorld(4, 2))
	f := uitest.Run(s, 80, 24, "enter", "down", "enter", "s", "t", "o", "p", "space", "6", "enter").Frame
	has(t, f, "The Engine wasn't stopped: after the pause, acme's late runs.", "Any agent paused before that stays paused.")
	if strings.Contains(f, "can't tell") {
		t.Errorf("a refusal reads as a stop nobody can tell of:\n%s", f)
	}

	h = &recordingHand{dids: []Did{{Unsure: true, Says: "skein engine did not finish"}}}
	m, _ = stopModel(t, h, openWorld(0, 0))
	m.Update(m.Update(pressed(m)())())
	has(t, m.View(), "skein can't tell yet whether the Engine stopped")
	if strings.Contains(m.View(), "wasn't stopped") {
		t.Errorf("a stop that was cut off reads as none:\n%s", m.View())
	}
}

// In an agent's session the page's Stop row names the command and selects
// nothing.
//
// What it costs when this fails: an agent stops the Engine under every other.
func TestAnAgentsAppStopsNoEngine(t *testing.T) {
	t.Parallel()
	m, s := stopModel(t, nil, openWorld(0, 0))
	has(t, m.View(), "nothing is lost · skein engine stop")
	if f := uitest.Run(s, 80, 24, "enter").Frame; m.Screen() != ScreenMac || strings.Contains(f, "▌›") {
		t.Errorf("↵ did something:\n%s", f)
	}
}
