package tui

// The find screen: "/" opens a filter over every fleet's agents by name, and
// enter opens the fleet of the agent it is on.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Hit is one agent the filter lets through, and the fleet it is in.
type Hit struct{ Fleet, Agent string }

// findTitle is the find screen's title.
const findTitle = "Find"

// hits is every agent of every fleet whose name holds query, in the order
// skein knows them: fleets as listed, agents as declared. The match ignores
// case, and an empty query lets every agent through.
func (w World) hits(query string) []Hit {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []Hit
	for _, f := range w.Fleets {
		for _, a := range f.Names {
			if strings.Contains(strings.ToLower(a), q) {
				out = append(out, Hit{Fleet: f.Name, Agent: a})
			}
		}
	}
	return out
}

// startFind opens the filter, empty, on the first agent.
func (m *Model) startFind() {
	m.finding, m.query, m.hit = true, "", 0
}

// findKey takes a key press while the filter is open: text goes into the
// query, backspace takes it out, the arrows move over the hits, esc closes
// the filter where it was opened, enter opens the hit the selection is on, and
// ctrl+c quits.
func (m *Model) findKey(msg tea.KeyPressMsg) tea.Cmd {
	switch a := keys.Lookup(msg.String(), keys.Typing); a {
	case keys.Quit:
		return tea.Quit
	case keys.CloseFind:
		m.finding = false
	case keys.Backspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query, m.hit = string(r[:len(r)-1]), 0
		}
	case keys.Clear:
		m.query, m.hit = "", 0
	case keys.Open:
		return m.openHit()
	case keys.Down, keys.Up:
		m.hit = keys.Selection{Row: m.hit}.Move(a, len(m.world.hits(m.query)), 1).Row
	case keys.None, keys.ToggleHelp, keys.CloseHelp, keys.Left, keys.Right, keys.Park, keys.Job, keys.Find, keys.Back, keys.OpenMac, keys.NewFleet, keys.Next, keys.Edit, keys.Home, keys.End:
		if t := msg.Text; t != "" && !strings.ContainsAny(t, "\x00\x1b") {
			m.query, m.hit = m.query+t, 0
		}
	}
	return nil
}

// openHit leaves the filter on the hit under the selection, held as the agent
// opened: on what it needs of a person, on its fleet's overview, else on its
// row of the start screen, or, once that is read and says it runs, on the
// overview, which says so. Where there is no hit it stays in the filter.
func (m *Model) openHit() tea.Cmd {
	hs := m.world.hits(m.query)
	if len(hs) == 0 {
		return nil
	}
	h := hs[min(m.hit, len(hs)-1)]
	m.opened, m.finding = &h, false
	at := slices.IndexFunc(m.world.needsOf(h.Fleet), func(n Need) bool { return n.Agent == h.Agent })
	if at < 0 && m.rosterSrc != nil {
		m.sawRun()
		cmd := m.startOn(h.Fleet)
		m.pickNext = h.Agent
		return cmd
	}
	m.openFleet(h.Fleet)
	if at >= 0 {
		m.act, m.placed = m.topRow()+at, true
	}
	return nil
}

// Opened is the agent the person opened from the filter, and whether they
// opened one.
func (m *Model) Opened() (Hit, bool) {
	if m.opened == nil {
		return Hit{}, false
	}
	return *m.opened, true
}

// findRows is the find screen: the query as typed, then a row for each agent
// it lets through with its fleet beside it, the one under the selection
// marked, or why there is none.
func (m *Model) findRows() []widgets.PanelRow {
	rows := []widgets.PanelRow{{Text: "/ " + m.query + "▏", Head: true}}
	hs := m.world.hits(m.query)
	switch {
	case m.world.Unread != "":
		for _, l := range m.world.unreadWords() {
			rows = append(rows, m.wrap(l, false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && m.src != nil && !m.seen:
		return append(rows, widgets.PanelRow{Text: wordReading, Dim: true})
	case len(hs) == 0 && strings.TrimSpace(m.query) == "":
		return append(rows, widgets.PanelRow{Text: "no fleet names an agent yet", Dim: true})
	case len(hs) == 0:
		return append(rows, widgets.PanelRow{Text: "no agent is named like " + m.query, Dim: true})
	}
	width := 0
	for _, h := range hs {
		width = max(width, ansi.StringWidth(h.Agent))
	}
	for i, h := range hs {
		pad := strings.Repeat(" ", width-ansi.StringWidth(h.Agent))
		rows = append(rows, widgets.PanelRow{Text: h.Agent + pad + "   " + h.Fleet, Sel: i == min(m.hit, len(hs)-1)})
	}
	return rows
}

// findTyped is the command a person types for the hit under the selection:
// its fleet's status, or the fleets skein knows.
func (m *Model) findTyped() string {
	hs := m.world.hits(m.query)
	if len(hs) == 0 {
		return "skein fleet list"
	}
	return "skein fleet show --fleet " + hs[min(m.hit, len(hs)-1)].Fleet
}
