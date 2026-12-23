package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// pickModel is the app on the Engine's page with its log, Restart and Stop
// under facts more lines, acting through h.
func pickModel(t *testing.T, h Hand, facts int) (*Model, uitest.Screen) {
	t.Helper()
	log := &MacPage{Edge: "its last 40 lines", Typed: "skein engine logs", AtEnd: true}
	for i := range 40 {
		log.Lines = append(log.Lines, MacLine{Text: "line " + strconv.Itoa(i+1) + "."})
	}
	page := &MacPage{Edge: "running since 09:02", Typed: "skein engine", Lines: []MacLine{{Start: true}, {Text: "Started          by a command"}}}
	for i := range facts {
		page.Lines = append(page.Lines, MacLine{Text: "fact " + strconv.Itoa(i+1) + "."})
	}
	page.Lines = append(page.Lines, MacLine{}, MacLine{Text: "Its log", Opens: "Its log", Page: log},
		MacLine{Text: "Restart          ", Restart: true}, MacLine{Text: "Stop             ", Stop: true})
	w := openWorld(4, 2)
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return *w }).
		ReadingMac(func(context.Context) []MacRow { return []MacRow{{Name: "Engine", Page: page}} }).Showing(*w)
	if h != nil {
		m.Acting(h)
	}
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "m", "enter")
	return m, s
}

// The Engine's log opens from its page at its newest line, and esc goes back
// to its row, then to This computer.
//
// What it costs when this fails: why the Engine did something is a file a
// person has to find, or the page opens on its oldest line.
func TestTheEnginesLogOpensAtItsEnd(t *testing.T) {
	t.Parallel()
	m, s := pickModel(t, &recordingHand{}, 0)
	has(t, m.View(), "▌› Its log", "↵  open", "↑↓  move")
	f := uitest.Run(s, 80, 24, "enter").Frame
	uitest.Golden(t, "engine-log-80", f)
	has(t, f, "This computer › Engine › Its log", "line 40.", "$ skein engine logs")
	if f = uitest.Run(s, 80, 24, "up").Frame; strings.Contains(f, "line 40.") {
		t.Errorf("up from the end moves nothing:\n%s", f)
	}
	has(t, uitest.Run(s, 80, 24, "down", "esc").Frame, "running since 09:02", "▌› Its log")
	if uitest.Run(s, 80, 24, "esc"); m.macPage != "" || m.Screen() != ScreenMac {
		t.Error("esc from the Engine's page is not This computer")
	}
}

// Restart runs its command at once, asking nothing with agents open, and the
// page says it is under way and then how it ended; a failure says so.
//
// What it costs when this fails: ↵ on Restart stops the Engine or asks for a
// count, or a restart that failed reads as done.
func TestRestartingTheEngineAsksNothing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		did  Did
		want string
	}{
		{Did{OK: true, Says: "the Engine is up: 3 fleets resumed"}, "Engine up in 0.0 s. 3 fleets resumed."},
		{Did{Says: "it did not stop"}, "The Engine didn't restart: it did not stop"},
	} {
		h := &recordingHand{dids: []Did{c.did}}
		m, s := pickModel(t, h, 0)
		f := uitest.Run(s, 80, 24, "down").Frame
		uitest.Golden(t, "engine-restart-80", f)
		has(t, f, "▌› Restart          agents keep running, their tool calls wait for it", "↵  restart")
		run := pressed(m)
		if run == nil {
			t.Fatalf("↵ on Restart runs nothing:\n%s", m.View())
		}
		has(t, m.View(), "Restarting the Engine…")
		if f = m.View(); strings.Contains(f, "▌› Stop") || strings.Contains(f, "▌› Restart") {
			t.Errorf("a restart under way offers another:\n%s", f)
		}
		m.Update(run())
		has(t, m.View(), c.want)
		if want := []string{"engine restart"}; !slices.Equal(h.ran, want) {
			t.Errorf("it ran %q, not %q", h.ran, want)
		}
	}
}

// On a page longer than the screen every row that can be chosen is reached,
// and only one in sight acts.
//
// What it costs when this fails: with many fleets, Stop is below the edge
// with no way to it, or ↵ restarts the Engine from a row nobody sees.
func TestALongEnginePageReachesItsRows(t *testing.T) {
	t.Parallel()
	m, s := pickModel(t, &recordingHand{}, 30)
	if f := m.View(); strings.Contains(f, "↵") || strings.Contains(f, "▌›") {
		t.Fatalf("a row out of sight is offered:\n%s", f)
	}
	f := uitest.Run(s, 80, 24, slices.Repeat([]string{"down"}, 60)...).Frame
	has(t, f, "▌› Stop", "↵  stop")
	has(t, uitest.Run(s, 80, 24, "up", "up").Frame, "▌› Its log")
	f = uitest.Run(s, 80, 24, slices.Repeat([]string{"up"}, 60)...).Frame
	has(t, f, "Started          by a command")
}

// An app that acts for nobody names the restart's command and reads the log
// alone.
//
// What it costs when this fails: an agent restarts the Engine under every
// other.
func TestAnAgentsAppRestartsNoEngine(t *testing.T) {
	t.Parallel()
	_, s := pickModel(t, nil, 0)
	f := uitest.Run(s, 80, 24, "down", "down").Frame
	has(t, f, "▌› Its log", "Restart          skein engine restart", "↵  open")
}

// ↵ on Start at login runs engine enable where it is off and disable where it
// is on, and says how that ended; an app that acts for nobody changes nothing.
//
// What it costs when this fails: the row says what is set and no key changes
// it, or ↵ turns it the wrong way.
func TestStartAtLoginRunsEnableOrDisable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		on         bool
		did        Did
		line, want string
	}{
		{false, Did{OK: true, Says: "start at login is on"}, "engine enable", "Start at login is on"},
		{true, Did{Says: "no session"}, "engine disable", "Start at login didn't change: no session"},
		{false, Did{Says: "start at login was not changed: no login service"}, "engine enable", "Start at login didn't change: no login service"},
	} {
		h := &recordingHand{dids: []Did{c.did}}
		page := &MacPage{Edge: "running", Lines: []MacLine{{Start: true}, {Text: "Start at login   set", Login: true, On: c.on}}}
		w := openWorld(4, 2)
		m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return *w }).
			ReadingMac(func(context.Context) []MacRow { return []MacRow{{Name: "Engine", Page: page}} }).Showing(*w).Acting(h)
		s := uitest.ModelScreen(m)
		f := uitest.Run(s, 80, 24, "m", "enter").Frame
		has(t, f, "▌› Start at login", "↵  "+strings.Fields(c.line)[1])
		run := pressed(m)
		if run == nil {
			t.Fatalf("↵ on Start at login runs nothing:\n%s", m.View())
		}
		has(t, m.View(), "Changing start at login…")
		m.Update(run())
		has(t, m.View(), c.want)
		if !slices.Equal(h.ran, []string{c.line}) {
			t.Errorf("it ran %q, not %q", h.ran, c.line)
		}
	}
}
