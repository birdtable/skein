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
// asks for them, and one with them asks again after readEvery. A fleet's
// overview left has its warnings seen.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	was := m.Fleet()
	cmd := m.update(msg)
	if was != "" && m.Fleet() != was {
		m.leave(was)
	}
	return cmd
}

// update is Update on the screen on show.
func (m *Model) update(msg tea.Msg) tea.Cmd {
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
		return m.seeMac(msg)
	case macTickMsg:
		return m.readMac(msg.opening)
	case ErrMsg:
		m.err = ""
		if msg.Err != nil {
			m.err = msg.Err.Error()
		}
	case tea.KeyPressMsg:
		if m.finding && !m.help {
			return m.findKey(msg)
		}
		a := keys.Lookup(msg.String(), m.scopes()...)
		switch a {
		case keys.Quit:
			return tea.Quit
		case keys.ToggleHelp:
			m.help = !m.help
		case keys.CloseHelp:
			m.help = false
		case keys.Down, keys.Up:
			if m.screen == ScreenFleet {
				m.act = keys.Selection{Row: m.act}.Move(a, m.acts(), 1).Row
				break
			}
			m.sel, m.placed = keys.Selection{Row: m.sel}.Move(a, len(m.picks()), 1).Row, true
		case keys.Left:
			m.tab(-1)
		case keys.Right:
			m.tab(1)
		case keys.Open:
			if f, ok := m.selected(); ok {
				m.openFleet(f.Name)
			}
		case keys.Back:
			m.back()
		case keys.OpenMac:
			return m.openMac()
		case keys.Find:
			m.startFind()
		case keys.None, keys.Park, keys.Job, keys.CloseFind, keys.Backspace:
			// no screen yet takes a park or a job, and the filter takes its own
		}
	}
	return nil
}
