package tui

import (
	"slices"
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
	tabs, more := m.tabs()
	engine, fix := "", ""
	if m.seen {
		engine = m.world.engineWord()
	}
	if m.following.engine {
		engine = markDoing + " Engine starting"
	}
	if m.world.Engine == EngineOther {
		fix = m.world.EngineWhy
	}
	out := []string{
		widgets.Brand(m.look, m.world.Version, engine, fix, !m.world.atRest(), m.width),
		widgets.TabBar(m.look, tabs, more, m.width),
	}
	title, edge, rows := fleetsTab, "", m.fleetRows()
	if f, ok := m.world.find(m.fleet); ok && m.screen == ScreenFleet {
		title, edge, rows = "Overview", m.world.edge(f), m.fleetOverview(f)
		if f.Read {
			edge = "" // the first rows say it
		}
	}
	if m.reads() {
		title, rows = m.readPanel()
	}
	if m.screen == ScreenMac {
		title, edge, rows = m.macPanel()
	}
	if m.screen == ScreenCommands {
		title, rows = commandsTitle, m.commandRows()
	}
	if m.screen == ScreenStop {
		title, edge = m.stopTitle()
		rows = m.stopPanel()
	}
	if m.screen == ScreenStart {
		title, edge, rows = "Start one agent", m.startEdge(), m.startPanel(m.height-frameRows)
	}
	if f, ok := m.world.find(m.fleet); ok && m.screen == ScreenAgents {
		title, edge, rows = f.Name+" › Agents", m.treeEdge(f), m.treeRows()
	}
	if m.screen == ScreenAgent {
		title, edge, rows = m.agentTitle(), m.agentEdge(), append([]widgets.PanelRow{{}}, m.agentPanel(m.height-frameRows-1)...)
	}
	if m.screen == ScreenStarting {
		title, edge, rows = m.run.agent, m.runEdge(), m.runPanel(m.height-frameRows)
	}
	if m.screen == ScreenNewFleet {
		title, edge, rows = m.nf.title(), m.newFleetEdge(), m.newFleetRows()
	}
	if m.finding {
		title, edge, rows = findTitle, m.world.total(), m.findRows()
	}
	if m.help {
		title, edge, rows = "Keys", "", helpRows(append(m.screenScopes(), keys.Help))
	}
	if m.screen == ScreenFleet && !m.help && !m.finding {
		rows = marked(rows, m.height-frameRows)
	} else {
		rows = window(rows, m.height-frameRows)
	}
	out = append(out, widgets.Panel(m.look, widgets.Rim{Title: title, Edge: edge, Foot: m.panelFoot(rows)}, rows, m.width, m.height-3)...)
	foot := widgets.KeyBar(m.look, m.barKeys(), m.typed(), m.width)
	if m.err != "" {
		foot = widgets.Strip(m.look, []widgets.Fact{{Value: m.err, Tone: ui.ToneBad}}, m.width)
	}
	return strings.Join(append(out, foot), "\n")
}

// counted is rows under the count line of the fleet on show, for a screen whose
// top edge says something else of it.
func (m *Model) counted(rows []widgets.PanelRow) []widgets.PanelRow {
	f, ok := m.world.find(m.fleet)
	if !ok {
		return append([]widgets.PanelRow{{}}, rows...)
	}
	return append([]widgets.PanelRow{{Text: f.Name + ": " + m.world.edge(f), Dim: true}}, rows...)
}

// The key bar's caps and words more than one screen shows.
const (
	capEsc     = "esc" // the key that leaves a screen
	wordOpen   = "open"
	wordMove   = "move"
	wordStart  = "start"
	wordBack   = "back"
	wordLeave  = "leave"
	wordAgain  = "Try again"
	wordFleets = "fleets"
)

// wrap is text over as many rows as the panel's width takes, never cut.
func (m *Model) wrap(text string, dim bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for l := range strings.SplitSeq(ansi.Wrap(text, max(m.width-6, 1), " "), "\n") {
		rows = append(rows, widgets.PanelRow{Text: l, Dim: dim})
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

// marked is rows cut to n around the selected one, the rows left above and
// below counted on the end rows: never cut silently.
func marked(rows []widgets.PanelRow, n int) []widgets.PanelRow {
	for len(rows) > 0 && rows[len(rows)-1].Text == "" {
		rows = rows[:len(rows)-1]
	}
	if len(rows) <= n || n < 3 {
		return window(rows, n)
	}
	at := max(slices.IndexFunc(rows, func(r widgets.PanelRow) bool { return r.Sel }), 0)
	from := min(max(at-n+2, 0), len(rows)-n)
	out := slices.Clone(rows[from : from+n])
	left := func(arrow string, cut []widgets.PanelRow) widgets.PanelRow {
		count := 0
		for _, r := range cut {
			if r.Text != "" {
				count++
			}
		}
		return widgets.PanelRow{Text: arrow + " " + strconv.Itoa(count) + " more", Dim: true}
	}
	if from > 0 {
		out[0] = left("↑", rows[:from+1])
	}
	if from+n < len(rows) {
		out[n-1] = left("↓", rows[from+n-1:])
	}
	return out
}
