package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// macTitle is the This Mac screen's title and its crumb.
const macTitle = "This Mac"

// A MacRow is one topic of the This Mac screen: its name and what is true of
// it. Unread is the row's text where it could not be read, which is never a
// reading of 0 or "ok" (R5).
type MacRow struct {
	Name string
	Text string
	// Unread is why the row could not be read, or "".
	Unread string
}

// A Mac is what the This Mac screen reads: the line over the rows, and a row
// each for the Engine, the accounts, the disk, the job slots and the data.
// The slots and the data are read without the Engine, so they are there while
// it is down.
type Mac struct {
	Ready string
	Rows  []MacRow
}

// A MacSource reads the Mac. The command wires it; a test hands in a Mac.
type MacSource func(ctx context.Context) Mac

// macMsg is a Mac read.
type macMsg struct{ mac Mac }

// ReadingMac is m reading the This Mac screen through src, each reading under
// the context Reading gave.
func (m *Model) ReadingMac(src MacSource) *Model {
	m.macSrc = src
	return m
}

// ShowingMac is m with mac as the last This Mac read: for a test.
func (m *Model) ShowingMac(mac Mac) *Model {
	m.mac, m.macRead = mac, true
	return m
}

// readMac is the command that reads the Mac, none where m has no source.
func (m *Model) readMac() tea.Cmd {
	src, parent := m.macSrc, m.ctx
	if src == nil || parent == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return macMsg{mac: src(ctx)}
	}
}

// macAgain asks for the Mac again after readEvery, while its screen is on.
func macAgain() tea.Cmd {
	return tea.Tick(readEvery, func(time.Time) tea.Msg { return macTickMsg{} })
}

// macTickMsg asks for the Mac again.
type macTickMsg struct{}

// macRows is the This Mac screen: its line, then a row each topic, the
// selected one marked. Until the first reading each row says it is being read.
func (m *Model) macRows() []widgets.PanelRow {
	if !m.macRead {
		return []widgets.PanelRow{{Text: "reading…", Dim: true}}
	}
	rows := []widgets.PanelRow{{Text: m.mac.Ready, Head: true}, {}}
	name := 0
	for _, r := range m.mac.Rows {
		name = max(name, ansi.StringWidth(r.Name))
	}
	for i, r := range m.mac.Rows {
		text := r.Text
		if r.Unread != "" {
			text = "unread: " + r.Unread
		}
		rows = append(rows, widgets.PanelRow{
			Text: r.Name + strings.Repeat(" ", name-ansi.StringWidth(r.Name)) + "   " + text,
			Sel:  i == m.macSel,
		})
	}
	return rows
}
