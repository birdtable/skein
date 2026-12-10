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

// ScreenFleets is the screen the app opens on: every fleet skein knows.
const ScreenFleets Screen = iota

// ScreenMac is This Mac: the Engine, the accounts, the disk, the job slots and the data.
const ScreenMac Screen = ScreenFleets + 1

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
	help          bool // the help overlay is open
	sel           int  // the selected row of the screen's rows that act
	placed        bool // the selection was put on this folder's fleet
	seen          bool // a world was read: until then the Engine is not named
	macSrc        MacSource
	mac           Mac
	macRead       bool // the This Mac screen was read at least once
	macSel        int  // the selected row of This Mac
}

// New is the root model, drawn in look, on the Fleets screen, reading nothing
// and with no size until the terminal says one.
func New(look widgets.Look) *Model { return &Model{look: look, screen: ScreenFleets} }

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
	was := ""
	if f, ok := m.selected(); ok {
		was = f.Name
	}
	m.world, m.seen = w, true
	for i, f := range w.Fleets {
		if (was != "" && f.Name == was) || (was == "" && !m.placed && f.Here) {
			m.sel, m.placed = i, true
		}
	}
	m.sel = min(max(m.sel, 0), max(len(w.Fleets)-1, 0))
}

// selected is the fleet the selection is on, if any.
func (m *Model) selected() (Fleet, bool) {
	if m.screen != ScreenFleets || m.sel >= len(m.world.Fleets) {
		return Fleet{}, false
	}
	return m.world.Fleets[m.sel], true
}

// scopes is the keys the screen on show takes: every screen's, the help
// overlay's while it is open, and the movement keys while it has rows.
func (m *Model) scopes() []keys.Scope {
	if m.help {
		return []keys.Scope{keys.Help, keys.All}
	}
	if m.screen == ScreenMac {
		return []keys.Scope{keys.Move, keys.Back, keys.All}
	}
	if len(m.world.Fleets) > 0 {
		return []keys.Scope{keys.Move, keys.Fleets, keys.All}
	}
	return []keys.Scope{keys.Fleets, keys.All}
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
