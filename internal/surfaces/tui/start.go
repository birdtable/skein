package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The words more than one screen says.
const (
	wordReading = "reading…" // a reading not back yet
	wordRunning = "running"
	wordDown    = "down"
	wordQueued  = "queued"
	wordOff     = "off"
	wordUnread  = "unread" // a reading that failed: never none or off (R5)
)

// rosterMsg is a roster read.
type rosterMsg struct{ roster Roster }

// openStart is the Start screen on fleet, reading its roster.
func (m *Model) openStart(fleet string) tea.Cmd {
	return m.startOn(fleet)
}

// startOn is openStart from a screen that named none of fleet's warnings.
func (m *Model) startOn(fleet string) tea.Cmd {
	m.screen, m.fleet, m.filter, m.pickSel, m.pickNext = ScreenStart, fleet, "", -1, ""
	m.startOpenedFrom = ScreenFleet
	m.roster = Roster{Fleet: fleet}
	return m.readRoster()
}

// readRoster is the command that reads the Start screen's fleet: none where m
// has no roster source.
func (m *Model) readRoster() tea.Cmd {
	src, parent, fleet := m.rosterSrc, m.ctx, m.fleet
	if src == nil || parent == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return rosterMsg{roster: src(ctx, fleet)}
	}
}

// seeRoster takes r as the Start screen's roster, where it is still that
// fleet's: the selection stays on the agent it was on, and opens on the
// default pick.
func (m *Model) seeRoster(r Roster) {
	if (m.screen == ScreenStarting || m.screen == ScreenAgents || m.screen == ScreenAgent) && r.Fleet == m.fleet {
		m.roster = r
		m.oneReading()
		return
	}
	if m.screen != ScreenStart || r.Fleet != m.fleet {
		return
	}
	was := m.picked()
	m.roster = r
	if want := m.pickNext; want != "" && r.Read {
		was, m.pickNext = want, ""
		if slices.ContainsFunc(r.Members, func(a Member) bool { return a.Name == want && a.Status == StatusRunning }) {
			m.openFleet(r.Fleet)
			m.openedRuns = true
			return
		}
	}
	shown := m.shown()
	m.pickSel = -1
	for i, c := range shown {
		if c.Name == was {
			m.pickSel = i
		}
	}
	if m.pickSel < 0 && len(shown) > 0 {
		m.pickSel = 0
		if m.filter == "" {
			m.pickSel = defaultPick(shown)
		}
	}
}

// shown is the Start screen's rows that select: every candidate, or those
// the filter matches.
func (m *Model) shown() []candidate { return matching(m.roster.candidates(), m.filter) }

// picked is the selected agent's name, "" for none.
func (m *Model) picked() string {
	if s := m.shown(); m.pickSel >= 0 && m.pickSel < len(s) {
		return s[m.pickSel].Name
	}
	return ""
}

// startKey takes a key press on the Start screen: a character joins the
// filter, backspace takes the last one off, and esc clears it, then goes back
// to the screen it was opened from. It is whether the key was taken.
func (m *Model) startKey(a keys.Action, msg tea.KeyPressMsg) bool {
	switch a {
	case keys.CloseFind:
		if m.filter == "" {
			m.screen = m.startOpenedFrom
			return true
		}
		m.setFilter("")
	case keys.Clear:
		m.setFilter("")
	case keys.Backspace:
		if r := []rune(m.filter); len(r) > 0 {
			m.setFilter(string(r[:len(r)-1]))
		}
	case keys.None:
		if t := msg.Text; t != "" && !strings.ContainsAny(t, "\t\r\n\x00\x1b") {
			m.setFilter(m.filter + t)
		}
	default:
		return false
	}
	return true
}

// setFilter is the filter at text, the selection on the closest match, or on
// the default pick where there is none.
func (m *Model) setFilter(text string) {
	m.filter, m.pickSel = text, 0
	if text == "" {
		m.pickSel = defaultPick(m.shown())
	}
}

// startEdge is the Start screen's words on the panel's top edge: how many are
// not running and the room under the cap, or what the filter matches.
func (m *Model) startEdge() string {
	r := m.roster
	switch {
	case !r.Read && r.Why != "":
		return wordUnread
	case !r.Read:
		return wordReading
	case m.filter != "":
		return strconv.Itoa(len(m.shown())) + " of " + strconv.Itoa(len(r.candidates())) + " match " + m.filter
	}
	return strconv.Itoa(len(r.candidates())) + " not running · " + r.room()
}

// startFoot is the lines kept free under a list that does not fit: how the last
// start went is said there, and the list stays where it is. A window with fewer
// than startList lines for the list keeps none.
const startFoot, startList = 4, 15

// startPanel is the Start screen in n lines: the agents, and how the last start
// from here went under them.
func (m *Model) startPanel(n int) []widgets.PanelRow {
	said := m.lastRows()
	rows := m.startRows(n - len(said))
	if len(said) == 0 && len(rows) >= n {
		rows = m.startRows(n - min(startFoot, max(n-startList, 0)))
	}
	return append(rows, said...)
}

// stateWide is the column of an agent's state, before what is said beside it.
const stateWide = 10

// startRows is the Start screen in n lines: the opening line, then each group
// with its heading, or the filter and what it matches; what does not fit is
// one counted row, never cut silently.
func (m *Model) startRows(n int) []widgets.PanelRow {
	r := m.roster
	switch {
	case !r.Read && r.Why != "":
		return m.wrap("Couldn't read "+m.fleet+"'s agents: "+r.Why, false)
	case !r.Read:
		return []widgets.PanelRow{{Text: wordReading, Dim: true}}
	}
	all, shown := r.candidates(), m.shown()
	width := 0
	for _, c := range all {
		width = max(width, ansi.StringWidth(c.Name))
	}
	line := func(c candidate) string {
		state, says := c.words(m.world.At, m.filter != "")
		if says != "" {
			state = padTo(state, stateWide) + says
		}
		return padTo(c.Name, width) + "    " + state
	}
	var rows []widgets.PanelRow
	at := make([]int, len(shown)) // each candidate's row
	if m.filter != "" {
		rows = append(rows, widgets.PanelRow{Text: m.filter}, widgets.PanelRow{})
		if len(shown) == 0 {
			return append(rows, widgets.PanelRow{Text: "No agent's name holds " + m.filter + ".", Dim: true})
		}
		for i, c := range shown {
			at[i] = len(rows)
			rows = append(rows, widgets.PanelRow{Text: line(c), Sel: i == m.pickSel})
		}
		return fit(rows, shown, at, n)
	}
	rows = append(rows, widgets.PanelRow{}, widgets.PanelRow{Text: opening(r.running(), len(all)), Dim: true}, widgets.PanelRow{})
	g := group(-1)
	for i, c := range shown {
		if c.group != g {
			g = c.group
			rows = append(rows, widgets.PanelRow{Text: heads[g], Head: true})
		}
		at[i] = len(rows)
		rows = append(rows, widgets.PanelRow{Text: line(c), Sel: i == m.pickSel})
	}
	return fit(rows, shown, at, n)
}

// opening is the Start screen's first line: what to do, and what is left out.
func opening(running, candidates int) string {
	switch {
	case candidates == 0:
		return "Every agent is running."
	case running == 1:
		return "Type to filter. The 1 running isn't listed."
	case running > 1:
		return "Type to filter. The " + strconv.Itoa(running) + " running aren't listed."
	}
	return "Type to filter."
}

// fit is rows in n lines: all of them where they fit; else the rows before
// the first that does not, a blank one, and one row counting the agents left out
// by what they are, while the selected row shows; else the window that shows it,
// with one row counting the agents above it and one those below.
func fit(rows []widgets.PanelRow, cs []candidate, at []int, n int) []widgets.PanelRow {
	if len(rows) <= n || n < 2 {
		return rows
	}
	sel := 0
	for i, r := range rows {
		if r.Sel {
			sel = i
		}
	}
	if n < 5 || sel >= n-2 {
		return scrolled(rows, cs, at, sel, n)
	}
	kept := slices.Clone(rows[:n-2])
	if kept[len(kept)-1].Head { // over nobody
		kept = kept[:len(kept)-1]
	}
	return append(kept, widgets.PanelRow{}, leftOut("↓", cs, at, n-2, len(rows)))
}

// scrolled is the n of rows that end on the selected one, sel, the first of
// them counting the agents above and, where rows follow, the last those below.
func scrolled(rows []widgets.PanelRow, cs []candidate, at []int, sel, n int) []widgets.PanelRow {
	last := sel == len(rows)-1
	if n < 3 {
		return window(rows, n)
	}
	from := sel - n + 1
	if !last {
		from++ // the count below takes a line
	}
	out := slices.Clone(rows[from : sel+1])
	if up := leftOut("↑", cs, at, 0, from+1); up.Text != "" {
		out[0] = up
	}
	if !last {
		out = append(out, leftOut("↓", cs, at, sel+1, len(rows)))
	}
	return out
}

// leftOut is the row that counts, by what they are, the agents whose rows are
// from from up to to, which arrow points at; its text is empty for none.
func leftOut(arrow string, cs []candidate, at []int, from, to int) widgets.PanelRow {
	counts, order := map[string]int{}, []string(nil)
	left := 0
	for i, c := range cs {
		if at[i] < from || at[i] >= to {
			continue
		}
		left++
		w := c.state()
		if counts[w] == 0 {
			order = append(order, w)
		}
		counts[w]++
	}
	if left == 0 {
		return widgets.PanelRow{}
	}
	parts := make([]string, 0, len(order))
	for _, w := range order {
		parts = append(parts, strconv.Itoa(counts[w])+" "+w)
	}
	more := arrow + " " + strconv.Itoa(left) + " more"
	if len(parts) > 0 {
		more += ": " + strings.Join(parts, " · ")
	}
	return widgets.PanelRow{Text: more, Dim: true}
}
