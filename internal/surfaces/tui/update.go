package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
)

// Init asks the terminal for its ground, so the look draws each role's half for it.
func (m *Model) Init() tea.Cmd { return tea.RequestBackgroundColor }

// Update takes the terminal's size and ground, puts an error on the error line,
// and does what the keymap says of a key: quits, or opens and closes the help overlay.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.look.Dark = msg.IsDark()
	case ErrMsg:
		m.err = ""
		if msg.Err != nil {
			m.err = msg.Err.Error()
		}
	case tea.KeyPressMsg:
		a := keys.Lookup(msg.String(), m.scopes()...)
		switch a {
		case keys.Quit:
			return tea.Quit
		case keys.ToggleHelp:
			m.help = !m.help
		case keys.CloseHelp:
			m.help = false
		case keys.Left, keys.Down, keys.Up, keys.Right:
			m.sel = m.sel.Move(a, len(m.rows), len(boardCols()))
		case keys.None, keys.Park, keys.Job:
			// no screen takes a park or a job
		}
	}
	return nil
}
