package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The words more than one screen says.
const (
	wordReading = "reading…" // a reading not back yet
	wordUnread  = "unread"   // a reading that failed: never none or off (R5)
	capEsc      = "esc"
)

// Status is where one of a fleet's agents stands for a start.
type Status int

// The statuses. Unread is the zero value: an agent whose state was not read is
// never off (R5).
const (
	StatusUnread  Status = iota
	StatusRunning        // working, idle, waiting on you, starting or standing down
	StatusDown           // stopped unexpectedly
	StatusOff            // exited, done or never started
	StatusHeld           // a person's stop holds it down
	StatusQueued         // a guard or its lead holds its start back
)

// A Member is one of a fleet's declared agents as the Start screen reads it:
// who it reports to ("" at the top), where it stands, whether only a start or
// a note starts it, and its newest call read, nil where none was.
type Member struct {
	Name, Lead string
	Status     Status
	OnDemand   bool
	Last       *time.Time
}

// A Roster is one fleet's agents and its cap, read when the Start screen opens.
// Cap is 0 where it was not read. Read is whether the agents were read; Why
// is why not.
type Roster struct {
	Fleet   string
	Members []Member
	Cap     int
	Read    bool
	Why     string
}

// A RosterSource reads one fleet's roster. The command wires it; a test hands
// one in.
type RosterSource func(ctx context.Context, fleet string) Roster

// rosterMsg is a roster read.
type rosterMsg struct{ roster Roster }

// A group is one heading of the Start screen, in the order they are drawn.
type group int

// The groups, each an agent a start can act on, by why a person would pick it.
const (
	groupDown group = iota
	groupLeads
	groupOff
	groupOnDemand
	groupHeld
	groupQueued
	groupUnread
)

// heads is each group's heading.
var heads = [...]string{ //nolint:gochecknoglobals // the headings, read by startRows
	groupDown:     "Went down",
	groupLeads:    "Others wait for it",
	groupOff:      "Off",
	groupOnDemand: "On demand, a note wakes them",
	groupHeld:     "Held by you",
	groupQueued:   "Queued",
	groupUnread:   "Unread",
}

// A candidate is a member a start can act on: its group, how many start with
// it, and the lead a queued member waits for, "" for none.
type candidate struct {
	Member
	group    group
	starts   int
	waitsFor string
}

// word is c's status in a person's words, with how many start with it.
func (c candidate) word() string {
	w := "off"
	switch {
	case c.Status == StatusDown:
		w = "down"
	case c.Status == StatusHeld:
		w = "held by you"
	case c.Status == StatusQueued && c.waitsFor != "":
		w = "queued · waits for " + c.waitsFor
	case c.Status == StatusQueued:
		w = "queued"
	case c.Status == StatusUnread:
		w = wordUnread
	case c.OnDemand:
		w = "on demand"
	}
	switch {
	case c.starts == 1:
		w += " · starts 1 with it"
	case c.starts > 1:
		w += " · starts " + strconv.Itoa(c.starts) + " with it"
	}
	return w
}

// waits is whether m would start once its lead is at its prompt: off or
// queued, and not only on demand.
func waits(m Member) bool {
	return !m.OnDemand && (m.Status == StatusOff || m.Status == StatusQueued)
}

// candidates is r's members a start can act on, in the screen's order: by
// group, then the roster's order. A lead's count is every member below it
// that waits for it, through members that wait too.
func (r Roster) candidates() []candidate {
	byLead := map[string][]Member{}
	status := map[string]Status{}
	for _, m := range r.Members {
		byLead[m.Lead] = append(byLead[m.Lead], m)
		status[m.Name] = m.Status
	}
	var count func(name string, seen map[string]bool) int
	count = func(name string, seen map[string]bool) int {
		n := 0
		for _, c := range byLead[name] {
			if waits(c) && !seen[c.Name] {
				seen[c.Name] = true
				n += 1 + count(c.Name, seen)
			}
		}
		return n
	}
	var out []candidate
	for _, m := range r.Members {
		if m.Status == StatusRunning {
			continue
		}
		c := candidate{Member: m, starts: count(m.Name, map[string]bool{m.Name: true})}
		if m.Status == StatusQueued && m.Lead != "" && status[m.Lead] != StatusRunning {
			if _, ok := status[m.Lead]; ok {
				c.waitsFor = m.Lead
			}
		}
		switch {
		case m.Status == StatusDown:
			c.group = groupDown
		case c.starts > 0:
			c.group = groupLeads
		case m.Status == StatusUnread:
			c.group = groupUnread
		case m.Status == StatusHeld:
			c.group = groupHeld
		case m.Status == StatusQueued:
			c.group = groupQueued
		case m.OnDemand:
			c.group = groupOnDemand
		default:
			c.group = groupOff
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b candidate) int { return int(a.group) - int(b.group) })
	return out
}

// running is how many of r's members run.
func (r Roster) running() int {
	n := 0
	for _, m := range r.Members {
		if m.Status == StatusRunning {
			n++
		}
	}
	return n
}

// room is the edge's words on the room left under the fleet's cap.
func (r Roster) room() string {
	run := r.running()
	switch free := r.Cap - run; {
	case r.Cap <= 0:
		return "room unread"
	case free <= 0:
		return "no room: " + strconv.Itoa(run) + " of " + strconv.Itoa(r.Cap) + " running"
	default:
		return "room for " + strconv.Itoa(free) + ": " + strconv.Itoa(run) + " of " + strconv.Itoa(r.Cap) + " running"
	}
}

// matching is cs whose name holds filter, any case, the closest first (the
// match nearest the name's start, then the shortest name) and the rest in
// their order. An empty filter is cs.
func matching(cs []candidate, filter string) []candidate {
	if filter == "" {
		return cs
	}
	f := strings.ToLower(filter)
	var out []candidate
	best, at := -1, 0
	for _, c := range cs {
		i := strings.Index(strings.ToLower(c.Name), f)
		if i < 0 {
			continue
		}
		if best < 0 || i < at || (i == at && len(c.Name) < len(out[best].Name)) {
			best, at = len(out), i
		}
		out = append(out, c)
	}
	if best > 0 {
		closest := out[best]
		out = append([]candidate{closest}, slices.Delete(out, best, best+1)...)
	}
	return out
}

// defaultPick is the row the Start screen opens on: the agent that went down
// most lately, else the one whose newest call is the latest, else the first.
func defaultPick(cs []candidate) int {
	pick, down := 0, false
	var at time.Time
	for i, c := range cs {
		isDown := c.Status == StatusDown
		switch {
		case down && !isDown:
			continue
		case isDown && !down:
			pick, down, at = i, true, time.Time{}
			if c.Last != nil {
				at = *c.Last
			}
		case c.Last != nil && c.Last.After(at):
			pick, at = i, *c.Last
		}
	}
	return pick
}

// openStart is the Start screen on fleet, reading its roster.
func (m *Model) openStart(fleet string) tea.Cmd {
	m.screen, m.fleet, m.filter, m.pickSel = ScreenStart, fleet, "", -1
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
	if m.screen != ScreenStart || r.Fleet != m.fleet {
		return
	}
	was := m.picked()
	m.roster = r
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

// typeKey takes a key typed on the Start screen: a character joins the filter
// and backspace takes the last one off, the selection then on the closest.
// It is whether the key was taken.
func (m *Model) typeKey(key string, text string) bool {
	switch {
	case key == "backspace":
		if m.filter == "" {
			return true
		}
		r := []rune(m.filter)
		m.filter = string(r[:len(r)-1])
	case text != "" && !strings.ContainsAny(text, "\t\r\n"):
		m.filter += text
	default:
		return false
	}
	m.pickSel = 0
	if m.filter == "" {
		m.pickSel = defaultPick(m.shown())
	}
	return true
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

// startRows is the Start screen in n lines: the opening line, then each group
// with its heading, or the filter and what it matches; what does not fit is
// one counted row, never cut silently.
func (m *Model) startRows(n int) []widgets.PanelRow {
	r := m.roster
	switch {
	case !r.Read && r.Why != "":
		return []widgets.PanelRow{{}, {Text: wordUnread + ": " + r.Why, Dim: true}}
	case !r.Read:
		return []widgets.PanelRow{{}, {Text: wordReading, Dim: true}}
	}
	all, shown := r.candidates(), m.shown()
	width := 0
	for _, c := range all {
		width = max(width, ansi.StringWidth(c.Name))
	}
	line := func(c candidate) string {
		return c.Name + strings.Repeat(" ", max(width-ansi.StringWidth(c.Name), 0)) + "   " + c.word()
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
	rows = append(rows, widgets.PanelRow{Text: opening(r.running(), len(all)), Dim: true}, widgets.PanelRow{})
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
// the first that does not, and one row counting the agents left out by what
// they are, while the selected row shows; else the window that shows it.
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
	if sel >= n-1 {
		return window(rows, n)
	}
	kept := rows[:n-1]
	counts, order := map[string]int{}, []string(nil)
	left := 0
	for i, c := range cs {
		if at[i] < n-1 {
			continue
		}
		left++
		w, _, _ := strings.Cut(c.word(), " · ")
		if counts[w] == 0 {
			order = append(order, w)
		}
		counts[w]++
	}
	parts := make([]string, 0, len(order))
	for _, w := range order {
		parts = append(parts, strconv.Itoa(counts[w])+" "+w)
	}
	more := "↓ " + strconv.Itoa(left) + " more"
	if len(parts) > 0 {
		more += ": " + strings.Join(parts, " · ")
	}
	return append(slices.Clone(kept), widgets.PanelRow{Text: more, Dim: true})
}
