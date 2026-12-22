// Package tui is skein's terminal app: one full-screen program whose root model holds
// the world it read, the screen on show, the terminal's size and an error line, and
// draws them in the app's frame: the brand line, the tabs, one panel and the key bar.
// It reads through the Source it is handed. Its colours are the widgets' Look, so it
// names none, and the hook links none of it.
package tui

import (
	"context"
	"errors"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Screen is one of the app's screens.
type Screen int

// The screens: Fleets, every fleet skein knows, one fleet's overview, and This
// Mac: the Engine, the accounts, the disk, the job slots and the data.
const (
	ScreenFleets Screen = iota
	ScreenFleet
	ScreenMac
)

// Model is the root model. It holds the world, the screen on show, the
// terminal's size and the error line, and is driven as go-console's uitest
// drives a model: Update returns only a command, and View the frame as text.
type Model struct {
	look          widgets.Look
	src           Source
	ctx           context.Context // what every reading of src is under
	world         World
	screen        Screen
	width, height int
	err           string
	help          bool   // the help overlay is open
	sel           int    // the selected row of the screen's rows that act
	placed        bool   // the selection was put on this folder's fleet
	seen          bool   // a world was read: until then the Engine is not named
	fleet         string // the fleet on show on ScreenFleet
	openHere      bool   // the first world opens on this folder's fleet
	told          bool   // Fleets said what a fleet is, and the person has moved on
	finding       bool   // the filter over every fleet's agents is open
	query         string
	hit           int                 // the selected hit of the filter
	opened        *Hit                // the agent the person opened from the filter
	warned        map[string][]string // each fleet's warnings a person has seen
	macSrc        MacSource
	mac           []MacRow // the This Mac screen, as last read
	macOpening    int      // counts the times This Mac was opened
}

// New is the root model, drawn in look, on the Fleets screen, reading nothing
// and with no size until the terminal says one.
func New(look widgets.Look) *Model { return &Model{look: look, screen: ScreenFleets} }

// OpenHere is m opening on this folder's fleet, where the first world it
// sees has one, and on Fleets where it has none.
func (m *Model) OpenHere() *Model {
	m.openHere = true
	return m
}

// Reading is m reading its world through src, each reading under ctx.
func (m *Model) Reading(ctx context.Context, src Source) *Model {
	m.src, m.ctx = src, ctx
	return m
}

// Showing is m showing w, as read: for a test, and for a world read before
// the app opens.
func (m *Model) Showing(w World) *Model {
	m.see(w)
	return m
}

// see takes w as the world: the selection stays on the fleet it was on, and
// opens on this folder's fleet.
func (m *Model) see(w World) {
	was := m.selKey()
	m.world, m.seen = w, true
	for i, p := range m.picks() {
		if (was != "" && m.keyOf(p) == was) || (was == "" && !m.placed && p.need < 0 && w.Fleets[p.fleet].Here) {
			m.sel, m.placed = i, true
		}
	}
	m.sel = min(max(m.sel, 0), max(len(m.picks())-1, 0))
	if m.openHere {
		m.openHere = false
		for _, f := range w.Fleets {
			if f.Here {
				m.screen, m.fleet = ScreenFleet, f.Name
			}
		}
	}
}

// Fleet is the fleet on show, "" on Fleets.
func (m *Model) Fleet() string {
	if m.screen != ScreenFleet {
		return ""
	}
	return m.fleet
}

// on is the tab lit: Fleets, the fleet on show, or "", none, on This Mac.
func (m *Model) on() string {
	switch m.screen {
	case ScreenFleet:
		return m.fleet
	case ScreenMac:
		return ""
	case ScreenFleets:
	}
	return fleetsTab
}

// tab moves to the tab by steps from the one lit, held at either end: the
// first is Fleets, and a fleet's tab opens its overview.
func (m *Model) tab(by int) {
	tabs, _ := m.world.tabs(m.on())
	at := 0
	for i, t := range tabs {
		if t.On {
			at = i
		}
	}
	at = min(max(at+by, 0), len(tabs)-1)
	if at == 0 {
		m.back()
		return
	}
	m.screen, m.fleet = ScreenFleet, tabs[at].Name
}

// back is Fleets, the selection on the fleet that was on show.
func (m *Model) back() {
	for i, p := range m.picks() {
		if m.screen == ScreenFleet && p.need < 0 && m.world.Fleets[p.fleet].Name == m.fleet {
			m.sel = i
		}
	}
	m.screen, m.told = ScreenFleets, true
}

// A pick is one row of Fleets that a person can select: a need, by its index
// in the world's needs, or a fleet, by its index in its fleets; the other is -1.
type pick struct{ need, fleet int }

// picks is Fleets' rows that select, in order: what needs you, then the fleets.
func (m *Model) picks() []pick {
	out := make([]pick, 0, len(m.world.Needs)+len(m.world.Fleets))
	for i := range m.world.Needs {
		out = append(out, pick{need: i, fleet: -1})
	}
	for i := range m.world.Fleets {
		out = append(out, pick{need: -1, fleet: i})
	}
	return out
}

// keyOf is p by name, so a selection outlives a reading that moves it.
func (m *Model) keyOf(p pick) string {
	if p.need >= 0 {
		n := m.world.Needs[p.need]
		return "need " + n.Fleet + "/" + n.Agent
	}
	return "fleet " + m.world.Fleets[p.fleet].Name
}

// selKey is the selected row by name, "" for none.
func (m *Model) selKey() string {
	if ps := m.picks(); m.sel < len(ps) {
		return m.keyOf(ps[m.sel])
	}
	return ""
}

// selected is the fleet the selection is on, if any.
// A need's fleet is the fleet it names.
func (m *Model) selected() (Fleet, bool) {
	ps := m.picks()
	if m.screen != ScreenFleets || m.sel >= len(ps) {
		return Fleet{}, false
	}
	if p := ps[m.sel]; p.need < 0 {
		return m.world.Fleets[p.fleet], true
	}
	return m.world.find(m.world.Needs[ps[m.sel].need].Fleet)
}

// scopes is the keys taken now: the help overlay's while it is open, else
// the screen's.
func (m *Model) scopes() []keys.Scope {
	if m.help {
		return []keys.Scope{keys.Help, keys.All}
	}
	return m.screenScopes()
}

// screenScopes is the keys the screen on show takes, which the help overlay
// opened on it lists: every screen's, its own, and the movement keys while it
// has rows.
func (m *Model) screenScopes() []keys.Scope {
	if m.finding {
		return []keys.Scope{keys.Typing}
	}
	if m.screen == ScreenFleet {
		return []keys.Scope{keys.Fleet, keys.Tabs, keys.Finds, keys.All}
	}
	if m.screen == ScreenMac {
		return []keys.Scope{keys.Fleet, keys.All}
	}
	out := []keys.Scope{keys.Fleets, keys.Tabs, keys.All}
	if len(m.world.Fleets) > 0 {
		out = append(out, keys.Finds)
	}
	if len(m.picks()) > 0 {
		out = append(out, keys.Move)
	}
	return out
}

// Screen is the screen on show.
func (m *Model) Screen() Screen { return m.screen }

// Size is the terminal's size as the model last heard it: 0 by 0 before then.
func (m *Model) Size() (width, height int) { return m.width, m.height }

// Err is the error line, or "".
func (m *Model) Err() string { return m.err }

// ErrMsg puts an error on the error line, where it stays until the next.
type ErrMsg struct{ Err error }

// ErrNoTerminal is Run's answer off a terminal: a full screen needs one to draw on.
var ErrNoTerminal = errors.New("skein's app draws on a terminal, and this is not one")

// Run runs m full screen on the process's terminal until it quits.
func Run(m *Model) error {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) { //nolint:forbidigo // cli.errors.3: asks whether the stream is a terminal and writes nothing; the program draws through bubbletea
		return ErrNoTerminal
	}
	_, err := tea.NewProgram(program{m}).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		// a SIGINT leaves as q does, the terminal restored by bubbletea:
		// nil, so no line lands under the prompt after the app
		return nil
	}
	return err
}

// program is m as bubbletea's own model, its view on the alternate screen.
type program struct{ m *Model }

func (p program) Init() tea.Cmd                           { return p.m.Init() }
func (p program) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return p, p.m.Update(msg) }
func (p program) View() tea.View {
	v := tea.NewView(p.m.View())
	v.AltScreen = true
	return v
}
