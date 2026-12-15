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
		if m.screen == ScreenStart {
			return tea.Batch(m.read(true), m.readRoster())
		}
		return m.read(true)
	case rosterMsg:
		m.seeRoster(msg.roster)
	case ErrMsg:
		m.err = ""
		if msg.Err != nil {
			m.err = msg.Err.Error()
		}
	case tea.KeyPressMsg:
		a := keys.Lookup(msg.String(), m.scopes()...)
		if a == keys.None && m.screen == ScreenStart && !m.help {
			m.typeKey(msg.String(), msg.Text)
			return nil
		}
		return m.press(a)
	}
	return nil
}

// press does what action a says on the screen on show.
func (m *Model) press(a keys.Action) tea.Cmd {
	switch a {
	case keys.Quit:
		return tea.Quit
	case keys.ToggleHelp:
		m.help = !m.help
	case keys.CloseHelp:
		m.help = false
	case keys.Down, keys.Up:
		m.move(a)
	case keys.Left:
		m.tab(-1)
	case keys.Right:
		m.tab(1)
	case keys.Open:
		return m.open()
	case keys.Back:
		m.back()
	case keys.Clear:
		if m.filter != "" {
			m.filter = ""
			m.pickSel = defaultPick(m.shown())
			return nil
		}
		m.screen = ScreenFleet
	case keys.None, keys.Park, keys.Job:
		// no screen yet takes a park or a job
	}
	return nil
}

// move moves the selection of the screen on show by one row.
func (m *Model) move(a keys.Action) {
	switch m.screen {
	case ScreenStart:
		m.pickSel = keys.Selection{Row: m.pickSel}.Move(a, len(m.shown()), 1).Row
	case ScreenFleet:
		if f, ok := m.world.find(m.fleet); ok {
			m.act = keys.Selection{Row: m.act}.Move(a, len(shownActions(f)), 1).Row
		}
	case ScreenFleets:
		m.sel = keys.Selection{Row: m.sel}.Move(a, len(m.picks()), 1).Row
	}
}

// open is ↵: on Fleets the selected row's fleet, on an overview the screen
// its selected action opens.
func (m *Model) open() tea.Cmd {
	switch m.screen {
	case ScreenFleets:
		if f, ok := m.selected(); ok {
			m.screen, m.fleet, m.act = ScreenFleet, f.Name, 0
		}
	case ScreenFleet:
		f, ok := m.world.find(m.fleet)
		if acts := shownActions(f); ok && m.act < len(acts) && acts[m.act].opens == ScreenStart {
			return m.openStart(f.Name)
		}
	case ScreenStart:
	}
	return nil
}
