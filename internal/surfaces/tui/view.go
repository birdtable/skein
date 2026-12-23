package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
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
	if m.world.Engine == EngineOther {
		fix = m.world.EngineWhy
	}
	out := []string{
		widgets.Brand(m.look, m.world.Version, engine, fix, !m.world.atRest(), m.width),
		widgets.TabBar(m.look, tabs, more, m.width),
	}
	title, edge, rows := fleetsTab, m.world.total(), m.fleetRows()
	if f, ok := m.world.find(m.fleet); ok && m.screen == ScreenFleet {
		title, edge, rows = f.Name, m.world.edge(f), m.fleetOverview(f)
	}
	if m.screen == ScreenMac {
		title, edge, rows = m.macPanel()
	}
	if m.screen == ScreenStop {
		title, edge = m.stopTitle()
		rows = m.stopPanel()
	}
	if m.screen == ScreenStart {
		title, edge, rows = "Start one agent", m.startEdge(), m.counted(m.startPanel(m.height-frameRows-1))
	}
	if f, ok := m.world.find(m.fleet); ok && m.screen == ScreenAgents {
		title, edge, rows = f.Name+" › Agents", m.treeEdge(f), m.treeRows()
	}
	if m.screen == ScreenAgent {
		title, edge, rows = m.agentTitle(), m.agentEdge(), m.counted(m.agentPanel(m.height-frameRows-1))
	}
	if m.screen == ScreenStarting {
		title, edge, rows = "Start "+m.run.agent, m.runEdge(), m.counted(m.runPanel(m.height-frameRows-1))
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

// panelFoot is the typed command where the key bar has no room for it, for the
// panel's bottom edge: "" where the bar shows it or one of rows says it already.
func (m *Model) panelFoot(rows []widgets.PanelRow) string {
	typed := m.typed()
	if typed == "" || (m.err == "" && widgets.BarHolds(m.look, m.barKeys(), typed, m.width)) {
		return ""
	}
	for _, r := range rows {
		if strings.Contains(r.Text, typed) {
			return ""
		}
	}
	return typed
}

// fleetRows is the Fleets screen: a row each fleet skein knows, the selected
// one marked, or why there are none.
func (m *Model) fleetRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	if !m.told {
		rows = append(append(rows, m.wrap("A fleet is all the coding agents one skein.toml lists.", true)...), widgets.PanelRow{})
	}
	if l := m.leftRows(); len(l) > 0 {
		rows = append(append(rows, l...), widgets.PanelRow{})
	}
	if e := m.engineRows(m.sel == 0); len(e) > 0 {
		rows = append(append(rows, e...), widgets.PanelRow{})
	}
	rows = append(rows, m.needRows()...)
	rows = append(rows, widgets.PanelRow{Text: "All fleets", Head: true})
	switch {
	case m.unreadForEngine():
		return append(rows, widgets.PanelRow{Text: "Shown once the Engine is up.", Dim: true})
	case m.world.Unread != "":
		for _, l := range m.world.unreadWords() {
			rows = append(rows, m.wrap(l, false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && !m.world.Counted && m.src != nil:
		rows = append(rows, widgets.PanelRow{Text: "reading your fleets…", Dim: true})
		if m.slow {
			rows = append(rows, m.wrap("This takes longer than it should: the Engine may be busy. If it stays like this, press q and run skein doctor.", false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && len(m.madeRows()) > 0:
		rows = append(rows, widgets.PanelRow{Text: "None is set up yet.", Dim: true})
		if m.offersNew() {
			rows = append(rows, m.newRows()...)
		}
		return rows
	case len(m.world.Fleets) == 0:
		if m.offersNew() {
			return append(append(rows, widgets.PanelRow{Text: "skein knows no fleet yet.", Dim: true}), m.newRows()...)
		}
		return append(rows, widgets.PanelRow{Text: "skein knows no fleet yet. skein fleet init makes one.", Dim: true})
	}
	width := 0
	for _, f := range m.world.Fleets {
		width = max(width, ansi.StringWidth(f.Name))
	}
	for i, f := range m.world.Fleets {
		rows = append(rows, widgets.PanelRow{Text: m.world.fleetLine(f, width), Sel: m.engineRow()+len(m.world.Needs)+i == m.sel})
	}
	if m.offersNew() {
		rows = append(rows, m.newRows()...)
	}
	return rows
}

// newRows is the row that makes a new fleet, and the one that adds a fleet
// whose skein.toml is there already.
func (m *Model) newRows() []widgets.PanelRow {
	return []widgets.PanelRow{
		{Text: "+ New fleet …", Sel: m.onNew()},
		{Text: "+ Add a fleet …   one that already has a skein.toml", Sel: m.onAdd()},
	}
}

// unreadForEngine is whether no fleet was read and the row that starts the
// Engine, above them, says why and what to do: nothing under it says so again.
func (m *Model) unreadForEngine() bool { return m.world.Unread != "" && m.engineRow() == 1 }

// needRows is what needs you across every fleet, oldest first, each row a
// pick, then each fleet still to be set up, or the one line that says nothing
// does, or that nobody could tell. Until the counts come, and while the
// Engine's row says why nothing was read, it is the fleets to set up alone.
func (m *Model) needRows() []widgets.PanelRow {
	rows, made := []widgets.PanelRow{{Text: needsHead, Head: true}}, m.madeRows()
	if !m.world.Counted && m.world.Unread == "" || m.unreadForEngine() {
		if len(made) == 0 {
			return nil
		}
		return append(append(rows, made...), widgets.PanelRow{})
	}
	if says := m.world.noNeeds(); len(m.world.Needs) == 0 && (len(made) == 0 || says != noNeed) {
		rows = append(rows, m.wrap(says, true)...)
	}
	for i, l := range m.world.needLines(m.world.Needs, false) {
		rows = append(rows, widgets.PanelRow{Text: l, Sel: m.engineRow()+i == m.sel})
	}
	return append(append(rows, made...), widgets.PanelRow{})
}

// The key bar's caps and words more than one screen shows.
const (
	capEsc     = "esc" // the key that leaves a screen
	wordOpen   = "open"
	wordMove   = "move"
	wordBack   = "back"
	wordFleets = "fleets"
)

// needsHead heads the rows that need a person, on Fleets and an overview.
const needsHead = "Needs you"

// wrap is text over as many rows as the panel's width takes, never cut.
func (m *Model) wrap(text string, dim bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for l := range strings.SplitSeq(ansi.Wrap(text, max(m.width-6, 1), " "), "\n") {
		rows = append(rows, widgets.PanelRow{Text: l, Dim: dim})
	}
	return rows
}

// typedRows are lines as a person types them, on one row where they fit and a
// row each where they don't. A long one goes on at a space, never at a
// hyphen, which would part a flag from its dashes.
func (m *Model) typedRows(lines ...[]string) []widgets.PanelRow {
	const joined = "\u2011" // a hyphen no wrap breaks at, and as wide as one
	text := "$ " + asTyped(lines...)
	if ansi.StringWidth(text) > m.width-6 {
		text = strings.ReplaceAll(text, " && ", " &&\n")
	}
	rows := m.wrap(strings.ReplaceAll(text, "-", joined), true)
	for i := range rows {
		rows[i].Text = strings.ReplaceAll(rows[i].Text, joined, "-")
	}
	return rows
}

// fleetOverview is a fleet's own screen: who in it needs you and why, oldest
// first, its agents that don't run by state, what happened since the person
// last looked, what the count on its edge does not say, and its folder, then
// its warnings and its actions; above them all, the Engine while it is down.
// The Engine's start, the needs and the actions are its rows that select.
func (m *Model) fleetOverview(f Fleet) []widgets.PanelRow {
	var needs, about []widgets.PanelRow
	lines := m.world.needLines(m.world.needsOf(f.Name), true)
	if len(lines) > 0 {
		needs = append(needs, widgets.PanelRow{Text: needsHead, Head: true})
	}
	for i, l := range lines {
		needs = append(needs, widgets.PanelRow{Text: l, Sel: m.topRow()+i == m.act})
	}
	if says := m.world.overview(f); says != "" {
		about = append(about, m.wrap(says, false)...)
	}
	if f.Dir != "" {
		about = append(about, widgets.PanelRow{Text: f.Dir, Dim: true})
	}
	top := m.engineRows(m.act == 0)
	if s, ok := m.fleetStart(); ok {
		top = m.fleetStartRows(f, s, m.act == 0)
	}
	var rows, found []widgets.PanelRow
	if m.openedRuns {
		found = m.wrap(m.opened.Agent+" is running.", false)
	}
	for _, part := range [][]widgets.PanelRow{m.leftRows(), top, found, needs, m.world.runRows(f), m.world.restRows(f), m.sinceRows(f), about, m.warnRows(f), actionRows(f, m.act-m.topRow()-len(lines))} {
		if len(part) > 0 {
			rows = append(append(rows, part...), widgets.PanelRow{})
		}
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

// typed is the command a person types for what the selection is on: the
// fleet's status, an agent's start, this computer's checks, or the fleets
// skein knows.
func (m *Model) typed() string {
	switch f, ok := m.selected(); {
	case m.help:
		return "" // the help is no screen of its own
	case m.finding:
		return m.findTyped()
	case m.screen == ScreenNewFleet:
		return m.newFleetTyped()
	case m.onEngine():
		return "" // the row says it, where a narrow bar would drop it
	case m.screen == ScreenStop:
		return "" // the screen says it, where a narrow bar would drop it
	case m.screen == ScreenMac && m.page() != nil:
		return m.page().Typed
	case m.onNew(), m.onAdd():
		return initLine
	case m.screen == ScreenMac, m.screen == ScreenFleets && !ok && len(m.picks()) > 0:
		return "skein doctor"
	case m.screen == ScreenStarting:
		if lines := m.runLines(); len(lines) > 0 {
			return asTyped(lines...)
		}
		return asTyped(m.lineOf(names.Start, m.run.agent))
	case m.screen == ScreenStart && m.canAct():
		return "" // the screen says it, under the agents
	case m.screen == ScreenStart && m.picked() != "" && m.hand != nil:
		return asTyped(m.lineOf(names.Start, m.picked()))
	case m.screen == ScreenStart && m.picked() != "":
		// in the fleet's own folder skein start names that fleet already
		if f, ok := m.world.find(m.fleet); ok && f.Here {
			return "skein agent start " + m.picked()
		}
		return "skein agent start " + m.picked() + " --fleet " + m.fleet
	case m.screen == ScreenAgents:
		return "skein agent --fleet " + m.fleet
	case m.needTyped() != "":
		return m.needTyped()
	case m.screen == ScreenAgent:
		return m.agentTyped()
	case m.screen == ScreenFleet, m.screen == ScreenStart:
		return "skein fleet show --fleet " + m.fleet
	case ok:
		return "skein fleet show --fleet " + f.Name
	}
	return "skein fleet list"
}

// startKeys is the Start screen's keys: any letter filters, so no other key
// works there.
func (m *Model) startKeys() []widgets.Key {
	esc := wordBack
	if m.filter != "" {
		esc = "clear"
	}
	out := []widgets.Key{{Cap: "type", Words: "to filter"}, {Cap: "↑↓", Words: wordMove}}
	if m.canAct() {
		out = append(out, widgets.Key{Cap: "↵", Words: "start"})
	}
	return append(out, widgets.Key{Cap: capEsc, Words: esc})
}

// fleetKeys is an overview's own keys.
func (m *Model) fleetKeys() []widgets.Key {
	out := []widgets.Key{{Cap: capEsc, Words: wordFleets}, {Cap: "←→", Words: "fleet", Least: true}}
	if m.acts() > 1 {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true})
	}
	if m.canStartEngine() {
		out = append(out, widgets.Key{Cap: "↵", Words: "start"})
	} else if _, ok := m.opens(); ok {
		f, _ := m.world.find(m.fleet)
		out = append(out, widgets.Key{Cap: "↵", Words: shownActions(f)[m.action()].verb})
	} else if verb := m.needVerb(); verb != "" {
		out = append(out, widgets.Key{Cap: "↵", Words: verb})
	}
	return out
}

// fleetsKeys is Fleets' own keys, with find where there is a fleet to find.
func (m *Model) fleetsKeys(find widgets.Key) []widgets.Key {
	mac, open := widgets.Key{Cap: "m", Words: "this computer"}, widgets.Key{Cap: "↵", Words: wordOpen}
	if m.canStartEngine() {
		open.Words = names.Last(names.Start)
	}
	var made []widgets.Key
	if m.maker != nil {
		made = []widgets.Key{{Cap: "n", Words: "new fleet"}}
	}
	if len(m.world.Fleets) > 0 {
		return append([]widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "←→", Words: "fleet", Least: true}, open, find, mac}, made...)
	}
	if m.canStartEngine() || m.onNew() || m.onAdd() {
		made = append([]widgets.Key{open}, made...)
	}
	return append(made, mac)
}

// barKeys is the key bar's keys for the screen on show: only keys that work
// there, the screen's own first, then quit and help.
func (m *Model) barKeys() []widgets.Key {
	var out []widgets.Key
	find := widgets.Key{Cap: "/", Words: "find"}
	switch {
	case m.help:
		out = append(out, widgets.Key{Cap: capEsc, Words: "close help"})
	case m.finding:
		return append(out, widgets.Key{Cap: "↵", Words: wordOpen}, widgets.Key{Cap: capEsc, Words: wordBack})
	case m.screen == ScreenStart:
		return m.startKeys()
	case m.screen == ScreenStarting:
		out = append(out, m.runKeys()...)
	case m.screen == ScreenNewFleet:
		out = append(out, m.newFleetKeys()...)
		if m.nf.typing {
			return out // q and ? are letters of the folder
		}
	case m.screen == ScreenMac:
		out = append(out, m.macKeys()...)
	case m.screen == ScreenStop:
		out = append(out, m.stopKeys()...)
		if m.stop.typing {
			return out // q and ? are text
		}
	case m.screen == ScreenAgents:
		out = append(append(out, m.treeKeys()...), find)
	case m.screen == ScreenAgent && m.one.typing:
		return m.agentKeys() // q and ? are letters of the note
	case m.screen == ScreenAgent:
		out = append(out, m.agentKeys()...)
	case m.screen == ScreenFleet:
		out = append(append(out, m.fleetKeys()...), find)
	default:
		out = append(out, m.fleetsKeys(find)...)
	}
	for _, b := range keys.For(keys.All) {
		if b.Foot && (!m.help || b.Action != keys.ToggleHelp) { // esc closes the help
			out = append(out, widgets.Key{Cap: b.Keys[0], Words: b.Help})
		}
	}
	return out
}
