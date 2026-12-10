package tui

import (
	"strings"

	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// frameRows is the lines the frame takes outside the panel's rows: the brand
// line, the tabs, the panel's two edges and the key bar.
const frameRows = 5

// View is the frame: the brand line, the tabs with Fleets lit, one panel titled
// with the screen, and the key bar, or the error line in its place, filling the
// terminal. Nothing is drawn before the terminal says its size.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	if line := tooSmall(m.width, m.height); line != "" {
		return line
	}
	on := fleetsTab
	if m.screen == ScreenMac {
		on = ""
	}
	tabs, more := m.world.tabs(on)
	engine := ""
	if m.seen {
		engine = m.world.engineWord()
	}
	out := []string{
		widgets.Brand(m.look, m.world.Version, engine, m.width),
		widgets.TabBar(m.look, tabs, more, m.width),
	}
	title, rows := fleetsTab, m.fleetRows()
	if m.screen == ScreenMac {
		title, rows = macTitle, m.macRows()
	}
	if m.help {
		title, rows = "Keys", helpRows(m.scopes())
	}
	out = append(out, widgets.Panel(m.look, title, "", window(rows, m.height-frameRows), m.width, m.height-3)...)
	foot := widgets.KeyBar(m.look, barKeys(m.scopes()), m.typed(), m.width)
	if m.err != "" {
		foot = widgets.Strip(m.look, []widgets.Fact{{Value: m.err, Tone: ui.ToneBad}}, m.width)
	}
	return strings.Join(append(out, foot), "\n")
}

// fleetRows is the Fleets screen: a row each fleet skein knows, the selected
// one marked, or why there are none.
func (m *Model) fleetRows() []widgets.PanelRow {
	rows := []widgets.PanelRow{{Text: "Fleets", Head: true}}
	switch {
	case m.world.Unread != "":
		return append(rows, widgets.PanelRow{Text: "unread: " + m.world.Unread, Dim: true})
	case len(m.world.Fleets) == 0 && !m.world.Counted && m.src != nil:
		return append(rows, widgets.PanelRow{Text: "reading…", Dim: true})
	case len(m.world.Fleets) == 0:
		return append(rows, widgets.PanelRow{Text: "skein knows no fleet yet. skein init makes one.", Dim: true})
	}
	width := 0
	for _, f := range m.world.Fleets {
		width = max(width, ansi.StringWidth(f.Name))
	}
	for i, f := range m.world.Fleets {
		rows = append(rows, widgets.PanelRow{Text: m.world.fleetLine(f, width), Sel: i == m.sel})
	}
	return rows
}

// window is rows cut to n, moved down so the selected row shows: the rows
// above it are never dropped while it fits.
func window(rows []widgets.PanelRow, n int) []widgets.PanelRow {
	if len(rows) <= n || n <= 0 {
		return rows
	}
	at := 0
	for i, r := range rows {
		if r.Sel {
			at = i
		}
	}
	from := max(at-n+1, 0)
	return rows[from : from+n]
}

// typed is the command a person types for what the selection is on: the
// fleet's status, or the fleets skein knows.
func (m *Model) typed() string {
	if m.screen == ScreenMac && !m.help {
		return "skein doctor"
	}
	if f, ok := m.selected(); ok && !m.help {
		return "skein status --project " + f.Name
	}
	return "skein projects"
}

// barKeys is the key bar's keys for scopes: the movement keys as one pair
// where the screen takes them, then each key of the table that asks to be
// on the footer.
func barKeys(scopes []keys.Scope) []widgets.Key {
	var out []widgets.Key
	for _, s := range scopes {
		if s == keys.Move {
			out = append(out, widgets.Key{Cap: "↑↓", Words: "move"})
		}
	}
	for _, b := range keys.For(scopes...) {
		if b.Foot {
			out = append(out, widgets.Key{Cap: b.Keys[0], Words: b.Help})
		}
	}
	return out
}
