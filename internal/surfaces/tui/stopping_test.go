package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The Stop row says how many of a fleet's running agents stand down and how
// many stay up with unsaved work, as its R3 readings say.
//
// What it costs when this fails: a person stops a fleet believing all of it
// goes down, while work R3 keeps running stays up unseen.
func TestTheStopRowCountsWhoStaysUp(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s    Standing
		want string
	}{
		{Standing{Down: 6}, "stands 6 down; none has unsaved work"},
		{Standing{Down: 5, Unsaved: []string{"lead"}}, "stands 5 down; 1 has unsaved work and stays up"},
		{Standing{Down: 4, Unsaved: []string{"builder-2", "lead"}}, "stands 4 down; 2 have unsaved work and stay up"},
	} {
		if got := c.s.Words(); got != c.want {
			t.Errorf("%+v says %q, want %q", c.s, got, c.want)
		}
	}
}

// told is a Stopper that tells lines, then returns err.
func told(err error, lines ...StopLine) Stopper {
	return func(_ context.Context, _ string, tell func(StopLine)) error {
		for _, l := range lines {
			tell(l)
		}
		return err
	}
}

// stopModel is acme's overview, stopping through st and choosing through ch,
// its clock at 19:42.
func stopModel(st Stopper, ch Chooser) *Model {
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(fourFleets()).Reading(context.Background(), nil).Stopping(st, ch)
	m.clock = func() time.Time { return time.Date(2026, 12, 10, 19, 42, 0, 0, time.UTC) }
	return m
}

// Choosing Stop stands the fleet down on its own screen, a line an agent as
// each lands, the one not down yet saying why and that the person can quit;
// once all stood down it says when it stopped.
//
// What it costs when this fails: a person who chose Stop sees nothing until
// the last agent is down, or can't tell which one is still finishing.
func TestStoppingShowsEachAgentAsItStandsDown(t *testing.T) {
	t.Parallel()
	hub := StopLine{Agent: "hub", Stand: StandDown, Words: "clean, pushed"}
	busy := StopLine{Agent: "builder-2", Stand: StandWaiting, Words: "finishing its turn, then it stands down"}
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	m := stopModel(func(ctx context.Context, fleet string, tell func(StopLine)) error {
		tell(hub)
		tell(busy)
		<-held
		return nil
	}, nil)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame
	if m.Screen() != ScreenStopping || !strings.Contains(f, "Standing acme down") ||
		!strings.Contains(f, "hub         ✓ clean, pushed") || !strings.Contains(f, "builder-2   … finishing its turn, then it stands down") ||
		!strings.Contains(f, "You can quit: builder-2 finishes on its own.") || !strings.Contains(f, "$ skein stop --project acme") {
		t.Errorf("the stop is not shown live, a line an agent:\n%s", f)
	}

	busy.Stand, busy.Words = StandDown, "clean, pushed"
	m = stopModel(told(nil, hub, busy), nil)
	f = uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame
	if m.Screen() != ScreenStopping || !strings.Contains(f, "✓ Stopped at 19:42. Everything was clean and pushed.") {
		t.Errorf("a stop where every agent stood down does not say when it stopped:\n%s", f)
	}

	m = stopModel(told(errors.New("the Engine took nothing")), nil)
	if f = uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame; !strings.Contains(f, "the Engine took nothing") {
		t.Errorf("a stop refused whole does not say why:\n%s", f)
	}
}

// An agent that can't push keeps running, and the screen after the stop
// offers its ways out with Leave it running selected, never Talk: each keeps
// the work, and the first changes nothing. Park parks it, through the app's
// chooser, and every way out goes back to the fleet's overview.
//
// What it costs when this fails: a person who presses enter on a stop
// that went wrong parks or interrupts an agent holding unpushed work.
func TestAnAgentThatCantPushIsLeftRunning(t *testing.T) {
	t.Parallel()
	var chose []Choice
	ch := func(_ context.Context, fleet, agent string, c Choice) error {
		if fleet == "acme" && agent == "builder-2" {
			chose = append(chose, c)
		}
		return nil
	}
	st := told(nil,
		StopLine{Agent: "hub", Stand: StandDown, Words: "clean, pushed"},
		StopLine{Agent: "builder-2", Stand: StandKept, Words: "can't push: origin refused it (no write access to the repo)"},
	)
	m := stopModel(st, ch)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "enter").Frame
	if m.Screen() != ScreenKept || !strings.Contains(f, "✓ 1 stood down, clean and pushed.") ||
		!strings.Contains(f, "✗ builder-2 can't push: origin refused it (no write access to the repo). It keeps running, so nothing is lost.") ||
		!strings.Contains(f, "▌› Leave it running") || strings.Contains(f, "▌› Talk") {
		t.Errorf("the kept screen does not select Leave it running:\n%s", f)
	}
	uitest.Run(s, 80, 24, "enter")
	if m.Screen() != ScreenFleet || len(chose) != 0 {
		t.Errorf("Leave it running did something (%v), or did not go back to the overview", chose)
	}
	m = stopModel(st, ch)
	s = uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "enter", "down", "down", "enter")
	if m.Screen() != ScreenFleet || len(chose) != 1 || chose[0] != ChoicePark {
		t.Errorf("Park chose %v, want a park, back on the overview", chose)
	}
}
