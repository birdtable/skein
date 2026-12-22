package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// macTitle is the This computer screen's title.
const macTitle = "This computer"

// A MacRow is one topic of the This computer screen: its name and what is true of
// it, or why it could not be read, which never reads as 0 or fine (R5). More is
// what else is true of it, a row each under Text.
type MacRow struct {
	Name, Text string
	More       []string
	Unread     string
	Attn       bool // drawn in the attention colour, More where there is any: it is near its end
}

// A MacSource reads the This computer screen's rows, in the order they are drawn.
// The command wires it; a test hands in rows.
type MacSource func(ctx context.Context) []MacRow

// macMsg is the rows read, and macTickMsg asks for them again, each for the
// opening of the screen that asked: a screen opened again reads once, not once
// for each time it was opened.
type (
	macMsg struct {
		opening int
		rows    []MacRow
	}
	macTickMsg struct{ opening int }
)

// ReadingMac is m reading the This computer screen through src when it opens,
// under the context Reading gave.
func (m *Model) ReadingMac(src MacSource) *Model {
	m.macSrc = src
	return m
}

// openMac is the This computer screen, reading its rows.
func (m *Model) openMac() tea.Cmd {
	m.screen = ScreenMac
	m.macOpening++
	return m.readMac(m.macOpening)
}

// readMac is the command that reads the rows for opening, while it is the one
// on show: none after it, or where m has no source.
func (m *Model) readMac(opening int) tea.Cmd {
	src, parent := m.macSrc, m.ctx
	if m.screen != ScreenMac || opening != m.macOpening || src == nil || parent == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return macMsg{opening: opening, rows: src(ctx)}
	}
}

// seeMac takes the rows read, and asks for them again after readEvery while
// the opening that asked is on show.
func (m *Model) seeMac(msg macMsg) tea.Cmd {
	m.mac = msg.rows
	if m.screen != ScreenMac || msg.opening != m.macOpening {
		return nil
	}
	return tea.Tick(readEvery, func(time.Time) tea.Msg { return macTickMsg{opening: msg.opening} })
}

// macRows is the This computer screen: a row each topic, its name in one column.
// Until the first reading it says it is reading.
func (m *Model) macRows() []widgets.PanelRow {
	if len(m.mac) == 0 {
		return []widgets.PanelRow{{}, {Text: wordReading, Dim: true}}
	}
	name := 0
	for _, r := range m.mac {
		name = max(name, ansi.StringWidth(r.Name))
	}
	rows := []widgets.PanelRow{{}}
	for _, r := range m.mac {
		text := r.Text
		if r.Unread != "" {
			text = "unread: " + r.Unread
		}
		rows = append(rows, widgets.PanelRow{Text: r.Name + strings.Repeat(" ", name-ansi.StringWidth(r.Name)) + "   " + text, Dim: r.Unread != "", Attn: r.Attn && len(r.More) == 0})
		for _, t := range r.More {
			rows = append(rows, widgets.PanelRow{Text: strings.Repeat(" ", name) + "   " + t, Attn: r.Attn})
		}
	}
	return rows
}
