package tui

import (
	"strconv"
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
	tabs, more := m.world.tabs(m.on())
	engine := ""
	if m.seen {
		engine = m.world.engineWord()
	}
	out := []string{
		widgets.Brand(m.look, m.world.Version, engine, m.width),
		widgets.TabBar(m.look, tabs, more, m.width),
	}
	title, edge, rows := fleetsTab, "", m.fleetRows()
	if f, ok := m.world.find(m.fleet); ok && m.screen == ScreenFleet {
		title, edge, rows = f.Name, m.world.running(f), m.fleetOverview(f)
	}
	if m.screen == ScreenStart {
		title, edge, rows = "Start one agent", m.startEdge(), m.startRows(m.height-frameRows)
	}
	if m.help {
		title, rows = "Keys", helpRows(m.scopes())
	}
	out = append(out, widgets.Panel(m.look, title, edge, window(rows, m.height-frameRows), m.width, m.height-3)...)
	foot := widgets.KeyBar(m.look, m.barKeys(), m.typed(), m.width)
	if m.err != "" {
		foot = widgets.Strip(m.look, []widgets.Fact{{Value: m.err, Tone: ui.ToneBad}}, m.width)
	}
	return strings.Join(append(out, foot), "\n")
}

// fleetRows is the Fleets screen: a row each fleet skein knows, the selected
// one marked, or why there are none.
func (m *Model) fleetRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	if !m.told {
		rows = append(rows, widgets.PanelRow{Text: "A fleet is the team of coding agents one skein.toml names.", Dim: true}, widgets.PanelRow{})
	}
	if n := m.world.open(); m.world.Engine == EngineDown && n > 0 {
		rows = append(rows, widgets.PanelRow{Text: "The Engine is down. " + agentsOpen(n) + " still open, but every tool"},
			widgets.PanelRow{Text: "call they make is refused until it's back."}, widgets.PanelRow{})
	}
	rows = append(rows, m.needRows()...)
	rows = append(rows, widgets.PanelRow{Text: "Fleets", Head: true})
	switch {
	case m.world.Unread != "":
		return append(rows, widgets.PanelRow{Text: "unread: " + m.world.Unread, Dim: true})
	case len(m.world.Fleets) == 0 && !m.world.Counted && m.src != nil:
		return append(rows, widgets.PanelRow{Text: wordReading, Dim: true})
	case len(m.world.Fleets) == 0:
		return append(rows, widgets.PanelRow{Text: "skein knows no fleet yet. skein init makes one.", Dim: true})
	}
	width := 0
	for _, f := range m.world.Fleets {
		width = max(width, ansi.StringWidth(f.Name))
	}
	for i, f := range m.world.Fleets {
		rows = append(rows, widgets.PanelRow{Text: m.world.fleetLine(f, width), Sel: len(m.world.Needs)+i == m.sel})
	}
	return rows
}

// needRows is what needs you across every fleet, oldest first, each row a
// pick, or the one line that says nothing does. Until the counts are read
// it is nothing, never a "nothing needs you" that was not read.
func (m *Model) needRows() []widgets.PanelRow {
	if !m.world.Counted {
		return nil
	}
	rows := []widgets.PanelRow{{Text: "Needs you, every fleet", Head: true}}
	if len(m.world.Needs) == 0 {
		return append(rows, widgets.PanelRow{Text: "Nothing needs you.", Dim: true}, widgets.PanelRow{})
	}
	width, why := 0, 0
	for _, n := range m.world.Needs {
		width, why = max(width, ansi.StringWidth(n.Fleet+"/"+n.Agent)), max(why, ansi.StringWidth(n.Reason))
	}
	for i, n := range m.world.Needs {
		rows = append(rows, widgets.PanelRow{Text: m.world.needLine(n, width, why), Sel: i == m.sel})
	}
	return append(rows, widgets.PanelRow{})
}

// agentsOpen is n agents, "are" or "is" with it.
func agentsOpen(n int) string {
	if n == 1 {
		return "1 agent is"
	}
	return strconv.Itoa(n) + " agents are"
}

// fleetOverview is a fleet's own screen: what of it runs, and its folder.
func (m *Model) fleetOverview(f Fleet) []widgets.PanelRow {
	says := m.world.overview(f)
	rows := []widgets.PanelRow{{}, {Text: says[0]}}
	if says[1] != "" {
		rows = append(rows, widgets.PanelRow{Text: says[1], Dim: true})
	}
	if acts := actionRows(f, m.act); len(acts) > 0 {
		rows = append(append(rows, widgets.PanelRow{}), acts...)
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
	switch f, ok := m.selected(); {
	case m.help:
	case m.screen == ScreenStart && m.picked() != "":
		// in the fleet's own folder skein start names that fleet already
		if f, ok := m.world.find(m.fleet); ok && f.Here {
			return "skein start " + m.picked()
		}
		return "skein start " + m.picked() + " --project " + m.fleet
	case m.screen == ScreenStart:
		return "skein status --project " + m.fleet
	case m.screen == ScreenFleet:
		return "skein status --project " + m.fleet
	case ok:
		return "skein status --project " + f.Name
	}
	return "skein projects"
}

// barKeys is the key bar's keys for the screen on show: only keys that work
// there, the screen's own first, then quit and help.
func (m *Model) barKeys() []widgets.Key {
	var out []widgets.Key
	switch {
	case m.help:
		out = append(out, widgets.Key{Cap: capEsc, Words: "close help"})
	case m.screen == ScreenStart:
		esc := "back"
		if m.filter != "" {
			esc = "clear"
		}
		return append(out, widgets.Key{Cap: "type", Words: "to filter"}, widgets.Key{Cap: "↑↓", Words: "move"}, widgets.Key{Cap: capEsc, Words: esc})
	case m.screen == ScreenFleet:
		out = append(out, widgets.Key{Cap: capEsc, Words: "fleets"}, widgets.Key{Cap: "←→", Words: "fleet"})
		if f, ok := m.world.find(m.fleet); ok {
			if acts := shownActions(f); m.act < len(acts) && acts[m.act].opens != ScreenFleets {
				out = append(out, widgets.Key{Cap: "↵", Words: "open"})
			}
		}
	case len(m.world.Fleets) > 0:
		out = append(out, widgets.Key{Cap: "↑↓", Words: "move"}, widgets.Key{Cap: "↵", Words: "open"})
	}
	for _, b := range keys.For(keys.All) {
		if b.Foot {
			out = append(out, widgets.Key{Cap: b.Keys[0], Words: b.Help})
		}
	}
	return out
}
