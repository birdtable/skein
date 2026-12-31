package tui

import (
	"cmp"
	"context"
	"slices"
	"strconv"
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
	// Says is a sentence over the rows, in place of a row.
	Says string
	// Opens is a row whose name says that it opens more: "Engine …".
	Opens bool
	Attn  bool // drawn in the attention colour, More where there is any: it is near its end
	// Page is what ↵ on the row opens, nil for a row that opens nothing,
	// though the selection stops on it.
	Page *MacPage
	// Down is the Engine's row while it isn't running, whose words, and those
	// its page opens on, are what of the world needs it.
	Down bool
	// Starts is a row unread only because the Engine isn't running, which ↵
	// starts to read it.
	Starts bool
}

// label is r's name as it is drawn.
func (r MacRow) label() string {
	if r.Opens {
		return r.Name + " …"
	}
	return r.Name
}

// A MacPage is what a row of This computer opens: what the top edge says, its
// lines, read with the row, and the command that says the same.
type MacPage struct {
	Edge  string
	Lines []MacLine
	Typed string
	AtEnd bool // it opens at its end, the newest line of a log
	// Slow reads the lines after Lines, once each time the page is opened,
	// since they take long. Nil reads none.
	Slow func(ctx context.Context) []MacLine
	// Meanwhile is what stands in their place until they are read: "reading…"
	// where it is empty.
	Meanwhile []MacLine
}

// A MacLine is one line of a page: Head heads a group, Attn is drawn in the
// attention colour, and Dim is an aside.
// Says is the page's own words, set at its edge and not in its column of rows.
// Cut is a line that is cut at the edge, its end the least of it, where any
// other wraps.
type MacLine struct {
	Text                 string
	Head, Attn, Dim, Cut bool
	Says                 bool
	// Start is where the Engine's start goes: its row while the Engine is down,
	// and how it ended. Restart is the row that restarts it, and Stop the one
	// that stops it: what each does now is said after its Text.
	Start, Restart, Stop bool
	// Keep is the row that leaves the page with nothing done, and Run the one
	// that runs skein with it, as typed. Neither is chosen where the app acts
	// for nobody.
	Keep bool
	Run  []string
	// Login is the Engine's start at login, on where On: ↵ changes it.
	Login, On bool
	// Opens is the name of the page ↵ on this line opens, Page.
	Opens string
	Page  *MacPage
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
	m.screen, m.macPage, m.macSub = ScreenMac, "", ""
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
	m.macRead = msg.rows
	if m.screen != ScreenMac || msg.opening != m.macOpening {
		return nil
	}
	again := tea.Tick(readEvery, func(time.Time) tea.Msg { return macTickMsg{opening: msg.opening} })
	if _, read := m.macSlow[m.macPage]; !read && m.engine.reads != "" && m.engine.reads == m.macPage {
		return tea.Batch(again, m.readSlow()) // the page was opened before its rows could be read
	}
	return again
}

// macShown is This computer's rows as they are drawn: as read, the Engine's by
// what needs it while it isn't running.
func (m *Model) macShown() []MacRow {
	out := slices.Clone(m.macRead)
	for i, r := range out {
		if r.Down {
			out[i] = m.engineDownRow(r)
		}
	}
	return out
}

// engineDownRow is r, the Engine's row while it isn't running: down where an
// agent is open or nobody could tell, and else at rest, which is no fault.
// Whether a start waits is in the Engine's own record, so only one that
// stopped by itself is said to be needed by nothing (R5).
func (m *Model) engineDownRow(r MacRow) MacRow {
	w, page := m.world, MacPage{Typed: asTyped([]string{names.Engine})}
	var top []MacLine
	switch n := w.open(); {
	case m.engine.doing && m.engine.again:
		r.Text, page.Edge = "restarting", "restarting"
		top = []MacLine{{Start: true}}
	case w.Engine == EngineNeverRan:
		r.Text, page.Edge = "not running · none has run on this computer yet", wordNotRunning
		top = []MacLine{{Text: "No Engine has run on this computer yet. Starting an agent starts it."}}
	case w.Engine != EngineDown || w.counting():
		r.Text, page.Edge = wordNotRunning, wordNotRunning
		top = []MacLine{{Start: true}}
	case w.atRest() && w.EngineRested:
		r.Text, page.Edge = "not running · nothing needs it now", wordNotRunning
		top = []MacLine{{Text: "Resting: nothing needs it. Starting an agent starts it."}, {Text: w.EngineEnded}}
	case w.atRest():
		r.Text, page.Edge = "not running · no agent is open", wordNotRunning
		top = []MacLine{{Text: "No agent is open. Whether a start waits is unread until the Engine runs. Starting an agent starts it."}, {Text: w.EngineEnded}}
	case n > 0:
		r.Text, r.Attn, page.Edge = "down · "+strconv.Itoa(n)+" agents' tool calls are refused", true, wordDown
		if n == 1 {
			r.Text = "down · 1 agent's tool calls are refused"
		}
		top = []MacLine{{Start: true}}
	default:
		r.Text, page.Edge = "not running · skein can't tell whether an agent is still open", wordNotRunning
		top = []MacLine{{Start: true}}
	}
	page.Lines = top
	if r.Page != nil {
		page.Lines = slices.Concat(top, r.Page.Lines)
	}
	r.Page = &page
	return r
}

// wordNotRunning is the Engine, down, where that is no fault.
const wordNotRunning = "not running"

// macOpens is the rows that open, by name, in order.
func (m *Model) macOpens() []string {
	var out []string
	for _, r := range m.macShown() {
		if r.Page != nil {
			out = append(out, r.Name)
		}
	}
	return out
}

// macOn is the selected row's name, the first that opens until a person
// moves, "" where none opens or a page is on show.
func (m *Model) macOn() string {
	opens := m.macOpens()
	if m.macPage != "" || len(opens) == 0 {
		return ""
	}
	if slices.Contains(m.macNames(), m.macSel) {
		return m.macSel
	}
	return opens[0]
}

// macNames is every row by name, in order.
func (m *Model) macNames() []string {
	rows := m.macShown()
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Name != "" {
			out = append(out, r.Name)
		}
	}
	return out
}

// macPageOn is the row ↵ opens, "" where the selected one opens nothing.
func (m *Model) macPageOn() string {
	if on := m.macOn(); slices.Contains(m.macOpens(), on) {
		return on
	}
	return ""
}

// moveMac moves the selection by one row, and a page longer than
// the screen by one line.
func (m *Model) moveMac(a keys.Action) {
	if p := m.page(); p != nil {
		m.movePage(p, a)
		return
	}
	if on, rows := m.macOn(), m.macNames(); on != "" {
		m.macSel = rows[keys.Selection{Row: slices.Index(rows, on)}.Move(a, len(rows), 1).Row]
	}
}

// pageSep stands between the names of a page and the page it opened.
const pageSep = " › "

// subs is the pages opened one from another, from the row's page on.
func (m *Model) subs() []string {
	if m.macSub == "" {
		return nil
	}
	return strings.Split(m.macSub, pageSep)
}

// page is the page on show, nil for the rows themselves.
func (m *Model) page() *MacPage {
	for _, r := range m.macShown() {
		if m.macPage == "" || r.Name != m.macPage || r.Page == nil {
			continue
		}
		p := r.Page
		for _, to := range m.subs() {
			at := slices.IndexFunc(p.Lines, func(l MacLine) bool { return l.Page != nil && l.Opens == to })
			if at < 0 {
				return nil
			}
			p = p.Lines[at].Page
		}
		return p
	}
	return nil
}

// macPanel is This computer's title, top edge and rows, or those of the page
// open on it. A page whose row can no longer be read says so.
func (m *Model) macPanel() (title, edge string, rows []widgets.PanelRow) {
	if m.macPage == "" {
		return macTitle, "", m.macRows()
	}
	title = macTitle + pageSep + m.macPage
	if m.macSub != "" {
		title += pageSep + m.macSub
	}
	p := m.page()
	if p == nil {
		return title, m.world.total(), m.unreadRows()
	}
	rows = m.pageRows(p)
	if !m.pageOn() {
		for i := range rows {
			rows[i].Sel = false // out of sight, it would move the page to itself
		}
	}
	return title, cmp.Or(p.Edge, m.world.total()), rows[m.pageTop():]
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
		out = append(out, keys.Rows)
		if m.macPageOn() != "" || m.macStartsOn() != "" {
			out = append(out, keys.Move)
		}
	} else if m.pageMoves() {
		out = append(out, keys.Rows)
	}
	if m.pageEnter() != "" {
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
		if m.pageMoves() {
			out = append(out, move)
		}
		if says := m.pageEnter(); says != "" {
			out = append(out, widgets.Key{Cap: "↵", Words: says})
		}
		return out
	case m.macOn() != "":
		out := []widgets.Key{{Cap: capEsc, Words: wordBack}, move}
		if m.macPageOn() != "" {
			out = append(out, widgets.Key{Cap: "↵", Words: wordOpen})
		} else if m.macStartsOn() != "" {
			out = append(out, widgets.Key{Cap: "↵", Words: "start the Engine and open"})
		}
		return out
	}
	return []widgets.Key{{Cap: capEsc, Words: wordBack}}
}

// pageRows is p's lines as the panel draws them.
func (m *Model) pageRows(p *MacPage) []widgets.PanelRow {
	rows, _ := m.pageLayout(p)
	return rows
}

// pageLayout is pageRows, and which of them can be chosen.
func (m *Model) pageLayout(p *MacPage) (rows []widgets.PanelRow, at []pageChoice) {
	rows = m.readRows()
	on := m.pickedOn(p)
	for _, l := range slices.Concat(p.Lines, m.slowLines(p)) {
		name := m.pick(l)
		sel := name != "" && name == on
		if l.Start {
			e, i := m.engineStartRows(sel)
			if i >= 0 {
				at = append(at, pageChoice{name, len(rows) + i})
			}
			rows = append(rows, e...)
			continue
		}
		if name != "" {
			at = append(at, pageChoice{name, len(rows)})
		}
		if l.Keep || l.Run != nil {
			rows = append(rows, widgets.PanelRow{Text: l.Text, Sel: sel})
			continue
		}
		if l.Login {
			wrapped := m.wrap(l.Text, false)
			wrapped[0].Sel = sel
			rows = append(rows, wrapped...)
			continue
		}
		if l.Stop || l.Restart || l.Page != nil {
			rows = append(rows, widgets.PanelRow{Text: l.Text + m.actWords(l), Sel: sel})
			continue
		}
		rows = append(rows, m.lineRows(l)...)
	}
	return rows, at
}

// lineRows is l, a line nothing is chosen on, as the panel draws it.
func (m *Model) lineRows(l MacLine) []widgets.PanelRow {
	if l.Text == "" || l.Head || l.Cut {
		return []widgets.PanelRow{{Text: l.Text, Head: l.Head, Attn: l.Attn, Dim: l.Dim}}
	}
	wrapped := m.wrap(l.Text, l.Dim)
	if l.Says {
		wrapped = m.says(l.Text, l.Dim)
	}
	for i := range wrapped {
		wrapped[i].Attn = l.Attn
	}
	return wrapped
}

// macRows is the This computer screen: a row each topic, its name in one column.
// Until the first reading it says it is reading.
func (m *Model) macRows() []widgets.PanelRow {
	if len(m.macRead) == 0 {
		return []widgets.PanelRow{{}, {Text: wordReading, Dim: true}}
	}
	name := 13 // the page's column
	for _, r := range m.macShown() {
		name = max(name, ansi.StringWidth(r.label()))
	}
	on, rows := m.macOn(), []widgets.PanelRow{{}}
	for _, r := range m.macShown() {
		if r.Says != "" {
			rows = append(append(rows, m.says(r.Says, false)...), widgets.PanelRow{})
			continue
		}
		text := r.Text
		if r.Unread != "" {
			text = "unread: " + r.Unread
		}
		rows = append(rows, widgets.PanelRow{Text: padTo(r.label(), name) + "   " + text, Dim: r.Unread != "", Attn: r.Attn && len(r.More) == 0, Sel: r.Name == on})
		for _, t := range r.More {
			rows = append(rows, widgets.PanelRow{Text: strings.Repeat(" ", name) + "   " + t, Attn: r.Attn})
		}
	}
	return rows
}
