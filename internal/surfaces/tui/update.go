package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
)

// readEvery is how often the counts are read again while the app is open.
const readEvery = 10 * time.Second

// readFor is how long one reading of the world may take before it is given up.
const readFor = 30 * time.Second

// worldMsg is a world read, and whether it holds the counts.
type worldMsg struct {
	world  World
	counts bool
}

// readMsg asks for the counts again.
type readMsg struct{}

// read is the command that reads the world through m's source: none where m
// has no source.
func (m *Model) read(counts bool) tea.Cmd {
	src, parent := m.src, m.ctx
	if src == nil || parent == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return worldMsg{world: src(ctx, counts), counts: counts}
	}
}

// Init asks the terminal for its ground, so the look draws each role's half for
// it, and reads the fleets and the Engine at once.
func (m *Model) Init() tea.Cmd { return tea.Batch(tea.RequestBackgroundColor, m.read(false)) }

// Update takes the terminal's size and ground, the world as read, an error for
// the error line, and does what the keymap says of a key: quits, moves the
// selection, or opens and closes the help overlay. A world without its counts
// asks for them, and one with them asks again after readEvery.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.look.Dark = msg.IsDark()
	case worldMsg:
		m.see(msg.world)
		if !msg.counts {
			return m.read(true)
		}
		return tea.Tick(readEvery, func(time.Time) tea.Msg { return readMsg{} })
	case readMsg:
		return m.read(true)
	case macMsg:
		m.mac, m.macRead = msg.mac, true
		m.macSel = min(m.macSel, max(len(msg.mac.Rows)-1, 0))
		if m.screen == ScreenMac {
			return macAgain()
		}
	case macTickMsg:
		if m.screen == ScreenMac {
			return m.readMac()
		}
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
		case keys.OpenMac:
			m.screen, m.macSel = ScreenMac, 0
			return m.readMac()
		case keys.GoBack:
			m.screen = ScreenFleets
		case keys.Down, keys.Up:
			if m.screen == ScreenMac {
				m.macSel = keys.Selection{Row: m.macSel}.Move(a, len(m.mac.Rows), 1).Row
				break
			}
			m.sel = keys.Selection{Row: m.sel}.Move(a, len(m.world.Fleets), 1).Row
		case keys.None, keys.Left, keys.Right, keys.Park, keys.Job:
			// no screen yet takes a fleet's tab, a park or a job
		}
	}
	return nil
}
