package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// dataModel is the app with no Engine running and the Data row selected,
// which reads as data once *up.
func dataModel(t *testing.T, h Hand, up *bool) (*Model, uitest.Screen) {
	t.Helper()
	world := func() World {
		w := World{Engine: EngineDown, Counted: true, Fleets: []Fleet{{Name: "acme", Agents: 8, Read: true}}}
		if *up {
			w.Engine = EngineUp
		}
		return w
	}
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return world() }).Showing(world()).
		ReadingMac(func(context.Context) []MacRow {
			data := MacRow{Name: "Data", Unread: "the Engine isn't running", Starts: true}
			if *up {
				data = MacRow{Name: "Data", Text: "412 MB", Page: &MacPage{Lines: []MacLine{{Text: "acme   400 MB"}},
					Slow: func(context.Context) []MacLine { return []MacLine{{Text: "acme   whole, 3 lines"}} }}}
			}
			return []MacRow{{Name: "Engine", Down: !*up, Page: &MacPage{}}, data}
		})
	if h != nil {
		m.Acting(h)
	}
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "m", "down")
	return m, s
}

// ↵ on a row only the Engine can read starts it, and the row's page says so
// first and then what it reads; the row alone starts nothing. Once the page is
// left the line is not said again.
//
// What it costs when this fails: Data says "unread" and nothing on the screen
// opens it, or looking at This computer starts the Engine.
func TestARowTheEngineReadsStartsItOnEnter(t *testing.T) {
	t.Parallel()
	up := false
	h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is up"}}}
	m, s := dataModel(t, h, &up)
	has(t, m.View(), "Data     unread: the Engine isn't running", "↵  start the Engine and open")
	if len(h.ran) != 0 {
		t.Fatalf("the row alone ran %q", h.ran)
	}
	run := pressed(m)
	if run == nil {
		t.Fatalf("↵ on Data starts nothing:\n%s", m.View())
	}
	has(t, m.View(), "This computer › Data", "Starting the Engine…", "$ skein engine start --apply")
	if again := pressed(m); again != nil {
		t.Error("↵ while it starts starts it again")
	}
	msg := run()
	m.Update(msg)
	has(t, m.View(), "Started the Engine to read this.", wordReading)
	up = true
	m.Update(m.readMac(m.macOpening)())
	uitest.Golden(t, "mac-data-started-80", m.View())
	has(t, m.View(), "Started the Engine to read this.", "acme   400 MB")
	if want := []string{"engine start --apply"}; !slices.Equal(h.ran, want) {
		t.Errorf("it ran %q, not %q", h.ran, want)
	}
	if f := uitest.Run(s, 80, 24, "esc", "enter").Frame; strings.Contains(f, "Started the Engine") || !strings.Contains(f, "acme   400 MB") {
		t.Errorf("opened again, the page still says it started the Engine:\n%s", f)
	}
}

// A start that fails says why on the page, with the row still unread, and an
// app that acts for nobody offers none.
//
// What it costs when this fails: Data stays at "reading", or an agent's app
// starts the Engine.
func TestARowTheEngineReadsSaysWhyItDidNotStart(t *testing.T) {
	t.Parallel()
	up := false
	h := &recordingHand{dids: []Did{{Says: "its database is locked"}}}
	m, _ := dataModel(t, h, &up)
	m.Update(pressed(m)())
	has(t, m.View(), "The Engine didn't start: its database is locked", "unread: the Engine isn't running")
	if strings.Contains(m.View(), wordReading) {
		t.Errorf("it says it is reading with no Engine up:\n%s", m.View())
	}
	m, _ = dataModel(t, nil, &up)
	if f := m.View(); pressed(m) != nil || strings.Contains(f, "start the Engine") {
		t.Errorf("an app with no hand offers to start the Engine:\n%s", f)
	}
}
