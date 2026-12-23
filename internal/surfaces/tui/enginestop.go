package tui

// Stopping the Engine, from its page of This computer. With no agent open it
// stops at once. With some it is refused until a person types how many are
// paused first, and what runs is read again before anything is done: a count
// that changed is asked again, and one that can't be read stops nothing.

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Pausable is what a stop that pauses every agent first would do now: how
// many it would pause, or Why it would pause nobody and stop nothing. Left is
// the open agents it would not pause, none where they weren't read.
type Pausable struct {
	N    int
	Why  string
	Left []OpenAgent
}

// An OpenAgent is an agent with a session open, and its fleet.
type OpenAgent struct{ Name, Fleet string }

// openNames is agents by name, those of one fleet together: "web-3 and web-4
// in acme, web-1 in shop".
func openNames(agents []OpenAgent) string {
	var fleets, out []string
	in := map[string][]string{}
	for _, a := range agents {
		if len(in[a.Fleet]) == 0 {
			fleets = append(fleets, a.Fleet)
		}
		in[a.Fleet] = append(in[a.Fleet], a.Name)
	}
	for _, f := range fleets {
		out = append(out, listed(in[f])+" in "+f)
	}
	return strings.Join(out, ", ")
}

// listed is words as a list: "a", "a and b", "a, b and c".
func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// stopping is one stop of the Engine from ↵ to its end. n is the agents open
// as last read, in says how many in each fleet, and why is why they can't all
// be paused, "" where they can.
type stopping struct {
	asked    int  // counts the readings, so a late one of a stop left is dropped
	checking bool // the reading is out, and nothing was stopped
	n        int
	in, why  string
	sel      int
	typing   bool // the count is being typed
	text     string
	sure     bool     // the reading out follows the typed count
	changed  bool     // that reading found another count
	doing    bool     // the command runs
	stopped  bool     // it ended with the Engine stopped
	told     []string // how it ended
}

// stopReadMsg is what runs, as the asked-th reading found it.
type stopReadMsg struct {
	asked int
	world World
	can   Pausable
}

// stoppedMsg is how the stop's command ended.
type stoppedMsg struct{ did Did }

// stopLine is the command that stops the Engine with n agents open: what is
// shown is what is run.
func stopLine(n int) []string {
	if n == 0 {
		return names.Argv(names.EngineStop)
	}
	return names.Argv(names.EngineStop, "--pause-first")
}

// openUnread is why how many agents are open can't be told, "" where every
// agent of every fleet was read: one nobody read is never none (R5).
func (w World) openUnread() string {
	switch {
	case w.Unread != "":
		return "your fleets couldn't be read: " + w.Unread
	case !w.Counted:
		return "what runs wasn't read"
	}
	for _, f := range w.Fleets {
		switch {
		case !f.Read && f.Why != "":
			return "what runs in " + f.Name + " couldn't be read: " + f.Why
		case !f.Read:
			return "what runs in " + f.Name + " couldn't be read"
		case f.Unread > 0:
			return "what " + strconv.Itoa(f.Unread) + " of " + f.Name + "'s agents " + doVerb(f.Unread) + " couldn't be read"
		}
	}
	return ""
}

// doVerb is "do" after n agents.
func doVerb(n int) string {
	if n == 1 {
		return "does"
	}
	return "do"
}

// openIn is how many agents are open in each fleet with any, in words.
func (w World) openIn() string {
	var in []string
	for _, f := range w.Fleets {
		if f.Running > 0 {
			in = append(in, strconv.Itoa(f.Running)+" in "+f.Name)
		}
	}
	return listed(in)
}

// stopWords is what the Engine page's Stop row says of what runs now.
func (m *Model) stopWords() string {
	says := "nothing runs, so nothing is lost"
	switch n := m.world.open(); {
	case !m.world.Counted && m.world.Unread == "":
		says = "reading what runs"
	case m.world.openUnread() != "":
		says = "not while what runs is unread"
	case n > 0:
		says = "asks first"
	}
	if m.hand == nil {
		says += " · " + names.Tool + " " + names.EngineStop
	}
	return says
}

// openStop is the stop's screen, reading what runs before it says anything.
func (m *Model) openStop() tea.Cmd {
	m.stop = stopping{asked: m.stop.asked}
	m.screen = ScreenStop
	return m.readStop()
}

// readStop reads what runs again and, where agents do, whether a stop could
// pause them all.
func (m *Model) readStop() tea.Cmd {
	m.stop.asked++
	m.stop.checking = true
	src, hand, parent, asked := m.src, m.hand, m.ctx, m.stop.asked
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 2*readFor)
		defer cancel()
		out := stopReadMsg{asked: asked, world: src(ctx, true)}
		if out.world.Engine == EngineUp && out.world.openUnread() == "" && out.world.open() > 0 {
			out.can = hand.Pausable(ctx, out.world.open())
		}
		return out
	}
}

// seeStop takes what runs: with none open the Engine is stopped, and with some
// only after their count was typed and is still true. A stop left meanwhile is
// dropped, and nothing stops.
func (m *Model) seeStop(msg stopReadMsg) tea.Cmd {
	s := &m.stop
	if msg.asked != s.asked || !s.checking {
		return nil
	}
	m.see(msg.world)
	was, sure := s.n, s.sure
	s.checking, s.sure = false, false
	s.n, s.in, s.why = msg.world.open(), msg.world.openIn(), ""
	why := msg.world.openUnread()
	switch {
	case msg.world.Engine == EngineDown:
		s.told, s.stopped = []string{"The Engine isn't running, so nothing was stopped."}, true
		return nil
	case msg.world.Engine != EngineUp:
		why = "the Engine couldn't be read"
	}
	if why != "" {
		s.told = []string{"The Engine wasn't stopped: " + why + "."}
		return nil
	}
	if s.n > 0 {
		s.why = msg.can.cant(s.n)
	}
	if s.n == 0 || sure && s.n == was && s.why == "" {
		return m.runStop()
	}
	s.changed = sure && s.why == "" // the count is another one: it is typed again
	s.typing, s.sel, s.text = s.changed, 0, ""
	return nil
}

// cant is why the n agents open can't all be paused, "" where they can: a
// stop pauses only the sessions skein holds, and would leave another's open
// with every tool call of theirs refused.
func (p Pausable) cant(n int) string {
	switch {
	case p.Why != "":
		return p.Why
	case p.N < n && len(p.Left) > 0:
		return "skein can't pause " + openNames(p.Left)
	case p.N < n: // who they are wasn't read
		return "skein can't pause " + strconv.Itoa(n-p.N) + " of them"
	case p.N > n:
		return "what runs changed while skein read it"
	}
	return ""
}

// runStop runs the stop.
func (m *Model) runStop() tea.Cmd {
	m.stop.doing = true
	hand, ctx, line := m.hand, m.ctx, stopLine(m.stop.n)
	return func() tea.Msg { return stoppedMsg{did: hand.Run(ctx, line)} }
}

// The openings of a stop's closing line, which says itself that nothing
// stopped, or nobody was paused either.
const (
	saysNotStopped = "the Engine was not stopped: "
	saysNonePaused = "the Engine was not stopped, and no agent was paused: "
)

// ranStop takes how the stop ended, and reads the fleets again.
func (m *Model) ranStop(msg stoppedMsg) tea.Cmd {
	s, says := &m.stop, msg.did.Says
	s.doing = false
	why, none := strings.CutPrefix(says, saysNonePaused)
	switch {
	case msg.did.OK && !strings.HasPrefix(says, "the Engine is stopped"):
		s.stopped, s.told = true, []string{sentence(says)}
	case msg.did.OK && s.n == 0:
		s.stopped, s.told = true, []string{"The Engine is stopped. The next command that needs it starts it."}
	case msg.did.OK:
		s.stopped, s.told = true, []string{openCount(s.n) + " paused and the Engine is stopped.", "They stay paused when it is up again. Starting a fleet brings back the ones this stop paused."}
	case none:
		s.told = []string{"Nothing was stopped, and nobody was paused. " + sentence(why)}
	case msg.did.Unsure:
		s.told = []string{"skein can't tell yet whether the Engine stopped: " + sentence(says)}
		if s.n > 0 {
			s.told = append(s.told, "Any agent paused before that stays paused.")
		}
	default:
		s.told = []string{"The Engine wasn't stopped: " + strings.TrimPrefix(says, saysNotStopped) + "."}
		if s.n > 0 {
			s.told = append(s.told, "Any agent paused before that stays paused.")
		}
	}
	return m.read(true)
}

// openCount is n agents and their verb.
func openCount(n int) string {
	if n == 1 {
		return "1 agent is"
	}
	return strconv.Itoa(n) + " agents are"
}

// stopRows is how many rows of the stop's screen select.
func (m *Model) stopRows() int {
	switch s := m.stop; {
	case s.checking, s.typing, s.doing, len(s.told) > 0:
		return 0
	case s.why != "":
		return 1
	}
	return 2
}

// chooseStop is ↵ on the stop's screen: keep the Engine running, the row
// selected first, or go on to type the count.
func (m *Model) chooseStop() tea.Cmd {
	switch {
	case m.stopRows() == 0:
		return nil
	case m.stop.sel == 0:
		return m.leaveStop()
	}
	m.stop.typing, m.stop.text, m.stop.changed = true, "", false
	return nil
}

// stopWord is what is typed to stop the Engine and its agents.
func (m *Model) stopWord() string { return names.Last(names.EngineStop) + " " + strconv.Itoa(m.stop.n) }

// typedStop is whether the whole of it was typed.
func (m *Model) typedStop() bool { return strings.TrimSpace(m.stop.text) == m.stopWord() }

// stopKey takes a key while the count is typed: every letter is text, q and ?
// with them.
func (m *Model) stopKey(msg tea.KeyPressMsg) tea.Cmd {
	s := &m.stop
	switch a := keys.Lookup(msg.String(), keys.Typing); a {
	case keys.Quit:
		return tea.Quit
	case keys.CloseFind:
		return m.leaveStop()
	case keys.Open:
		if m.typedStop() {
			s.typing, s.sure = false, true
			return m.readStop()
		}
	case keys.Backspace:
		if r := []rune(s.text); len(r) > 0 {
			s.text = string(r[:len(r)-1])
		}
	default:
		if t := msg.Text; t != "" && !strings.ContainsAny(t, "\x00\x1b") && len(s.text) < 40 {
			s.text += t
		}
	}
	return nil
}

// leaveStop is esc: the Engine's page, read again, or This computer once the
// Engine is stopped. A reading out is dropped, so nothing stops after it, and
// a command that runs is not left: its end would be seen by nobody.
func (m *Model) leaveStop() tea.Cmd {
	if m.stop.doing {
		return nil
	}
	stopped := m.stop.stopped
	m.stop = stopping{asked: m.stop.asked}
	page := m.macPage
	cmd := m.openMac()
	if !stopped {
		m.macPage = page
	}
	return cmd
}

// stopTitle is the stop screen's title and its top edge.
func (m *Model) stopTitle() (title, edge string) {
	s := m.stop
	edge = m.world.total()
	if s.n != m.world.open() && s.n > 0 && len(s.told) == 0 {
		edge = strconv.Itoa(s.n) + " running" // read since the fleets were
	}
	if s.typing {
		return m.stopAll(), edge
	}
	if m.stopRows() > 0 { // it stands on the Engine's page
		if p := m.page(); p != nil && p.Edge != "" {
			edge = p.Edge
		}
		return macTitle + pageSep + macEngine, edge
	}
	return "Stop the Engine", edge
}

// stopAll is the row that pauses every agent and stops the Engine.
func (m *Model) stopAll() string {
	if m.stop.n == 1 {
		return "Stop the Engine and its 1 agent"
	}
	return "Stop the Engine and its " + strconv.Itoa(m.stop.n) + " agents"
}

// stopPanel is the stop's screen: what is done now, how it ended, the count
// being typed, or why the Engine can't stop and the rows that say what then.
func (m *Model) stopPanel() []widgets.PanelRow {
	s := m.stop
	switch {
	case s.checking:
		return []widgets.PanelRow{{Text: "Reading what runs…", Dim: true}}
	case s.doing && s.n > 0:
		return m.wrap("Pausing the agents, then stopping the Engine…", false)
	case s.doing:
		return m.wrap("Stopping the Engine…", false)
	case len(s.told) > 0:
		var rows []widgets.PanelRow
		for _, t := range s.told {
			rows = append(rows, m.wrap(t, false)...)
		}
		return rows
	case s.typing:
		return m.stopTyping()
	}
	keeps, their, cant := strconv.Itoa(s.n)+" running agents", "their tool calls, so Stop alone isn't offered while they run.", "They can't all"
	second := "The second row pauses each agent at its prompt, then stops the Engine. You type the count to confirm."
	if s.n == 1 {
		keeps, their, cant = "1 running agent", "its tool calls, so Stop alone isn't offered while it runs.", "It can't"
		second = "The second row pauses the agent at its prompt, then stops the Engine. You type the count to confirm."
	}
	rows := append([]widgets.PanelRow{{}}, m.says("The Engine keeps "+keeps+". Stopping it now would refuse "+their, false)...)
	if s.why != "" {
		rows = append(append(rows, widgets.PanelRow{}), m.says(cant+" be paused for a stop now: "+s.why+".", false)...)
	}
	rows = append(rows, widgets.PanelRow{}, widgets.PanelRow{Text: "Keep it running", Sel: s.sel == 0})
	if s.why == "" {
		rows = append(rows, widgets.PanelRow{Text: m.stopAll() + " …", Sel: s.sel == 1}, widgets.PanelRow{})
		rows = append(rows, m.says(second, true)...)
	}
	return rows
}

// stopTyping is what stopping the Engine and its agents does, the count to
// type and the command ↵ runs.
func (m *Model) stopTyping() []widgets.PanelRow {
	says := []string{
		"First the " + strconv.Itoa(m.stop.n) + " agents are paused, " + m.stop.in + ", then the Engine stops.",
		"Their files and conversations are kept for their next start.",
		"If one can't be paused now, nobody is paused and nothing stops.",
	}
	if m.stop.n == 1 {
		says = []string{
			"First the agent is paused, then the Engine stops.",
			"Its files and conversation are kept for its next start.",
			"If it can't be paused now, nothing stops.",
		}
	}
	var rows []widgets.PanelRow
	for _, l := range says {
		rows = append(rows, m.wrap(l, false)...)
	}
	rows = append(rows, widgets.PanelRow{})
	if m.stop.changed {
		rows = append(rows, m.wrap("What runs changed, so nothing was stopped: now "+openCount(m.stop.n)+" open.", false)...)
	}
	rows = append(rows, widgets.PanelRow{Text: "Type " + m.stopWord() + " to go on: " + m.stop.text + "▏"})
	return slices.Concat(rows, m.runsRow(stopLine(m.stop.n)))
}

// stopKeys is the stop screen's keys, only those that work now.
func (m *Model) stopKeys() []widgets.Key {
	s := m.stop
	switch {
	case s.doing:
		return nil
	case s.typing && m.typedStop():
		return []widgets.Key{{Cap: "↵", Words: names.Last(names.EngineStop)}, {Cap: capEsc, Words: "keep it running"}}
	case s.typing:
		return []widgets.Key{{Cap: "type", Words: m.stopWord()}, {Cap: capEsc, Words: "keep it running"}}
	case m.stopRows() == 0:
		return []widgets.Key{{Cap: capEsc, Words: wordBack}}
	}
	out := []widgets.Key{{Cap: capEsc, Words: wordBack}}
	if m.stopRows() > 1 {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true})
	}
	return append(out, widgets.Key{Cap: "↵", Words: wordOpen})
}

// stopScopes is the keys the stop's screen takes.
func (m *Model) stopScopes() []keys.Scope {
	switch {
	case m.stop.typing:
		return []keys.Scope{keys.Typing}
	case m.stop.doing:
		return []keys.Scope{keys.All}
	case m.stopRows() > 0:
		return []keys.Scope{keys.Chosen, keys.All, keys.Chooses, keys.Rows}
	}
	return []keys.Scope{keys.Chosen, keys.All}
}

// onStop is whether ↵ on the page open opens the stop: a person's app, on the
// page's Stop row.
func (m *Model) onStop() bool {
	return m.src != nil && m.onPick(pickStop)
}

// pageOn is whether the row of the page open that selects is in sight.
func (m *Model) pageOn() bool {
	p := m.page()
	if m.screen != ScreenMac || p == nil {
		return false
	}
	at := slices.IndexFunc(m.pageRows(p), func(r widgets.PanelRow) bool { return r.Sel })
	top := m.pageTop()
	return at >= top && at < top+m.height-frameRows
}
