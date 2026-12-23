package tui

// A row of This computer that only a running Engine can read, such as Data:
// ↵ on it starts the Engine, opens the row's page and reads it there. The row
// alone starts nothing.

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// macStartsOn is the selected row that ↵ starts the Engine to read, "" for
// any other: in a person's app alone, while the Engine isn't running and no
// start of it is under way.
func (m *Model) macStartsOn() string {
	down := m.world.Engine == EngineDown || m.world.Engine == EngineNeverRan
	if m.screen != ScreenMac || !down || m.hand == nil || m.ctx == nil || m.engine.doing {
		return ""
	}
	on := m.macOn()
	for _, r := range m.macShown() {
		if r.Name == on && r.Starts && r.Page == nil {
			return on
		}
	}
	return ""
}

// startToRead opens the page of the row on and starts the Engine to read it.
func (m *Model) startToRead(on string) tea.Cmd {
	m.macPage, m.macTop, m.macPick = on, 0, ""
	delete(m.macSlow, on)
	m.engine = engineStart{doing: true, reads: on}
	return m.runEngine(engineMsg{reads: on}, engineLine())
}

// startedToRead takes how that start ended, and reads the rows again.
func (m *Model) startedToRead(msg engineMsg) tea.Cmd {
	m.engine = engineStart{reads: msg.reads}
	switch {
	case msg.did.Unsure:
		m.engine.told = "skein can't tell yet whether the Engine started: " + msg.did.Says
	case !msg.did.OK:
		m.engine.told = "The Engine didn't start: " + msg.did.Says
	default:
		m.engine.up, m.engine.told = true, "Started the Engine to read this."
		m.world.Engine = EngineUp // until the next reading says for itself
	}
	if m.macPage != msg.reads {
		m.engine = engineStart{} // left meanwhile: the rows say how it is now
	}
	if m.screen != ScreenMac {
		return m.read(true)
	}
	m.macOpening++ // its rows are read again now, and once
	return tea.Batch(m.read(true), m.readMac(m.macOpening))
}

// readRows is the first lines of the page a start of the Engine was for: the
// start under way with its command, or how it ended. None on any other.
func (m *Model) readRows() []widgets.PanelRow {
	switch {
	case m.engine.reads == "" || m.engine.reads != m.macPage:
		return nil
	case m.engine.doing:
		return append([]widgets.PanelRow{{Text: "Starting the Engine…"}}, m.wrap("$ "+asTyped(engineLine()), true)...)
	case m.engine.told == "":
		return nil
	}
	return append(m.wrap(m.engine.told, false), widgets.PanelRow{})
}

// unreadRows is a page whose row could not be read: why, or that it is being
// read, where the Engine was just started for it.
func (m *Model) unreadRows() []widgets.PanelRow {
	rows := m.readRows()
	if m.engine.doing && len(rows) > 0 {
		return rows
	}
	why := wordUnread
	for _, r := range m.macShown() {
		switch {
		case r.Name != m.macPage || r.Unread == "":
		case r.Starts && len(rows) > 0 && m.engine.up && m.world.Engine == EngineUp:
			why = wordReading
		default:
			why = strings.Join([]string{wordUnread, r.Unread}, ": ")
		}
	}
	return append(rows, m.wrap(why, true)...)
}
