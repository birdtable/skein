// Package tui is skein's terminal app: one full-screen program whose root model holds
// the screen on show, the terminal's size and an error line. Every screen extends it.
// It reads nothing. Its colours are the widgets' Look, so it names none, and the
// hook links none of it.
package tui

import (
	"errors"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Screen is one of the app's screens. The root is the only one so far.
type Screen int

// ScreenRoot is the screen the app opens on.
const ScreenRoot Screen = iota

// Model is the root model. It holds the screen on show, the terminal's size and
// the error line, and is driven as go-console's uitest drives a model: Update
// returns only a command, and View the frame as text.
type Model struct {
	look          widgets.Look
	screen        Screen
	width, height int
	err           string
	help          bool // the help overlay is open
	rows          [][]string
	sel           keys.Selection
}

// New is the root model, drawn in look, on the root screen, with no size until
// the terminal says one.
func New(look widgets.Look) *Model { return &Model{look: look, screen: ScreenRoot} }

// scopes is the keys the screen on show takes: every screen's, and the help
// overlay's while it is open, and the movement keys while the board has rows.
func (m *Model) scopes() []keys.Scope {
	if m.help {
		return []keys.Scope{keys.Help, keys.All}
	}
	if len(m.rows) > 0 {
		return []keys.Scope{keys.Move, keys.All}
	}
	return []keys.Scope{keys.All}
}

// SetRows gives the board its rows: a cell for each of the board's columns, in their order.
func (m *Model) SetRows(rows [][]string) { m.rows = rows }

// Selection is the board's selected cell, kept across a resize.
func (m *Model) Selection() keys.Selection { return m.sel }

// Screen is the screen on show.
func (m *Model) Screen() Screen { return m.screen }

// Size is the terminal's size as the model last heard it: 0 by 0 before then.
func (m *Model) Size() (width, height int) { return m.width, m.height }

// Err is the error line, or "".
func (m *Model) Err() string { return m.err }

// ErrMsg puts an error on the error line, where it stays until the next.
type ErrMsg struct{ Err error }

// ErrNoTerminal is Run's answer off a terminal: a full screen needs one to draw on.
var ErrNoTerminal = errors.New("skein tui draws on a terminal, and this is not one")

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
