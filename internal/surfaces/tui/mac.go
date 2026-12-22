package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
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
	// Page is what ↵ on the row opens, nil for a row that opens nothing,
	// which the selection skips.
	Page *MacPage
}

// A MacPage is what a row of This computer opens: what the top edge says, its
// lines, read with the row, and the command that says the same.
type MacPage struct {
	Edge  string
	Lines []MacLine
	Typed string
}

// A MacLine is one line of a page: Head heads a group, Attn is drawn in the
// attention colour, and Dim is an aside.
// Cut is a line that is cut at the edge, its end the least of it, where any
// other wraps.
type MacLine struct {
	Text                 string
	Head, Attn, Dim, Cut bool
	// Stop is the row that stops the Engine: what runs is said after its Text.
	Stop bool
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
	m.screen, m.macPage = ScreenMac, ""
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

// macOpens is the rows that open, by name, in order.
func (m *Model) macOpens() []string {
	var out []string
	for _, r := range m.mac {
		if r.Page != nil {
			out = append(out, r.Name)
		}
	}
	return out
}

// macOn is the selected row's name, the first that opens until a person
// moves, "" where none does or a page is on show.
func (m *Model) macOn() string {
	opens := m.macOpens()
	if m.macPage != "" || len(opens) == 0 {
		return ""
	}
	if slices.Contains(opens, m.macSel) {
		return m.macSel
	}
	return opens[0]
}

// moveMac moves the selection by one row that opens, and a page longer than
// the screen by one line.
func (m *Model) moveMac(a keys.Action) {
	if over := m.pageOver(); over > 0 {
		m.macTop = keys.Selection{Row: min(m.macTop, over)}.Move(a, over+1, 1).Row
		return
	}
	opens := m.macOpens()
	if on := m.macOn(); on != "" {
		m.macSel = opens[keys.Selection{Row: slices.Index(opens, on)}.Move(a, len(opens), 1).Row]
	}
}

// page is the page on show, nil for the rows themselves.
func (m *Model) page() *MacPage {
	for _, r := range m.mac {
		if m.macPage != "" && r.Name == m.macPage {
			return r.Page
		}
	}
	return nil
}

// macPanel is This computer's title, top edge and rows, or those of the page
// open on it. A page whose row can no longer be read says so.
func (m *Model) macPanel() (title, edge string, rows []widgets.PanelRow) {
	if m.macPage == "" {
		return macTitle, "", m.macRows()
	}
	title = macTitle + " › " + m.macPage
	p := m.page()
	if p == nil {
		why := wordUnread
		for _, r := range m.mac {
			if r.Name == m.macPage && r.Unread != "" {
				why = wordUnread + ": " + r.Unread
			}
		}
		return title, "", m.wrap(why, true)
	}
	rows = m.pageRows(p)
	if !m.onStop() {
		for i := range rows {
			rows[i].Sel = false // out of sight, it would move the page to itself
		}
	}
	return title, p.Edge, rows[m.pageTop():]
}

// pageOver is how many lines of the page open are past the screen's end, 0 or
// less for none, or where no page is.
func (m *Model) pageOver() int {
	p := m.page()
	if p == nil {
		return 0
	}
	return len(m.pageRows(p)) - (m.height - frameRows)
}

// macScopes is the keys This computer takes, or the page open on it.
func (m *Model) macScopes() []keys.Scope {
	out := []keys.Scope{keys.Fleet, keys.All}
	if m.macOn() != "" {
		out = append(out, keys.Move, keys.Rows)
	} else if m.pageOver() > 0 {
		out = append(out, keys.Rows)
	}
	if m.onStop() {
		out = append(out, keys.Move)
	}
	return out
}

// pageTop is the first line shown of the page open.
func (m *Model) pageTop() int { return min(m.macTop, max(m.pageOver(), 0)) }

// macKeys is This computer's keys: its rows', or its page's.
func (m *Model) macKeys() []widgets.Key {
	move := widgets.Key{Cap: "↑↓", Words: wordMove, Least: true}
	switch {
	case m.macPage != "":
		out := []widgets.Key{{Cap: capEsc, Words: wordBack}}
		if m.pageOver() > 0 {
			out = append(out, move)
		}
		if m.onStop() {
			out = append(out, widgets.Key{Cap: "↵", Words: names.Stop})
		}
		return out
	case m.macOn() != "":
		return []widgets.Key{{Cap: capEsc, Words: wordFleets}, move, {Cap: "↵", Words: wordOpen}}
	}
	return []widgets.Key{{Cap: capEsc, Words: wordFleets}}
}

// pageRows is p's lines as the panel draws them.
func (m *Model) pageRows(p *MacPage) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for _, l := range p.Lines {
		if l.Stop {
			rows = append(rows, widgets.PanelRow{Text: l.Text + m.stopWords(), Sel: m.hand != nil})
			continue
		}
		if l.Text == "" || l.Head || l.Cut {
			rows = append(rows, widgets.PanelRow{Text: l.Text, Head: l.Head, Attn: l.Attn, Dim: l.Dim})
			continue
		}
		wrapped := m.wrap(l.Text, l.Dim)
		for i := range wrapped {
			wrapped[i].Attn = l.Attn
		}
		rows = append(rows, wrapped...)
	}
	return rows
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
	on, rows := m.macOn(), []widgets.PanelRow{{}}
	for _, r := range m.mac {
		text := r.Text
		if r.Unread != "" {
			text = "unread: " + r.Unread
		}
		rows = append(rows, widgets.PanelRow{Text: r.Name + strings.Repeat(" ", name-ansi.StringWidth(r.Name)) + "   " + text, Dim: r.Unread != "", Attn: r.Attn && len(r.More) == 0, Sel: r.Name == on})
		for _, t := range r.More {
			rows = append(rows, widgets.PanelRow{Text: strings.Repeat(" ", name) + "   " + t, Attn: r.Attn})
		}
	}
	return rows
}
