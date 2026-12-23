package tui

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
)

// ExecCommand is tea's, named here so that what makes one needs no Charm.
type ExecCommand = tea.ExecCommand

// An Enterer is a Hand that takes the person at the terminal into an agent's
// session, the app off the screen until they are back.
type Enterer interface {
	Enter(ctx context.Context, fleet, agent string) ExecCommand
}

// enteredMsg is the person back from an agent's session, or why they never got
// there. The agent's own screen names the agent, and whether its session opened
// in a window of its own.
type enteredMsg struct {
	fleet, name string
	window      bool
	err         error
}

// needAt is the need selected on the overview, false for none.
func (m *Model) needAt() (Need, bool) {
	ns, at := m.world.needsOf(m.fleet), m.act-m.topRow()
	if m.screen != ScreenFleet || at < 0 || at >= len(ns) {
		return Need{}, false
	}
	return ns[at], true
}

// needPicked is the need selected on Fleets, false for none.
func (m *Model) needPicked() (Need, bool) {
	ps := m.picks()
	if m.screen != ScreenFleets || m.sel >= len(ps) || ps[m.sel].need < 0 {
		return Need{}, false
	}
	return m.world.Needs[ps[m.sel].need], true
}

// hasScreen is whether n is an agent's with a screen of its own here: one its
// fleet declares, where the app can read it.
func (m *Model) hasScreen(n Need) bool {
	f, ok := m.world.find(n.Fleet)
	return ok && m.agentSrc != nil && slices.Contains(f.Names, n.Agent)
}

// verbOf is n's verb here: an agent with no screen of its own to open is
// talked to.
func (m *Model) verbOf(n Need) string {
	if n.Verb == VerbOpen && !m.hasScreen(n) {
		return VerbTalk
	}
	return n.Verb
}

// needVerb is what ↵ does on the overview's selected need, "" for nothing: one
// that goes into a session only where this app can take a person there.
func (m *Model) needVerb() string {
	n, ok := m.needAt()
	if !ok {
		return ""
	}
	verb := m.verbOf(n)
	if _, can := m.hand.(Enterer); !can && (verb == VerbAnswer || verb == VerbTalk) {
		return ""
	}
	return verb
}

// needTyped is the command a person types for the selected need, on the
// overview or on Fleets, "" where the need has none of its own.
func (m *Model) needTyped() string {
	if n, ok := m.needPicked(); ok && m.hasScreen(n) {
		return asTyped(m.lineIn(n.Fleet, names.Show, n.Agent))
	}
	n, ok := m.needAt()
	if !ok {
		return ""
	}
	switch m.verbOf(n) {
	case VerbAnswer, VerbTalk:
		return asTyped(m.lineIn(n.Fleet, names.Open, n.Agent))
	case VerbOpen:
		return asTyped(m.lineIn(n.Fleet, names.Show, n.Agent))
	}
	return ""
}

// openNeed is ↵ on a need of the overview.
func (m *Model) openNeed() tea.Cmd {
	n, _ := m.needAt()
	switch m.needVerb() {
	case VerbStart:
		cmd := m.startOn(m.fleet)
		m.pickNext = n.Agent
		return cmd
	case VerbOpen:
		return m.openAgentIn(n.Fleet, n.Agent)
	case VerbAnswer, VerbTalk:
		in, ok := m.hand.(Enterer)
		if !ok {
			return nil
		}
		m.err = ""
		return tea.Exec(in.Enter(m.ctx, m.fleet, n.Agent), func(err error) tea.Msg { return enteredMsg{err: err} })
	}
	return nil
}

// openAgentIn is the screen of fleet's agent name, which esc leaves for the
// screen on show. From another agent's it leaves for the one that agent's would,
// and from another fleet's screen for the overview of fleet.
func (m *Model) openAgentIn(fleet, name string) tea.Cmd {
	if m.screen == ScreenAgent {
		m.sawDeed()
		m.screen = m.one.from
	}
	if m.screen == ScreenFleet {
		m.leave(m.fleet) // its overview named its warnings
	}
	m.sawRun()
	if m.screen != ScreenFleets && m.fleet != fleet {
		m.openFleet(fleet)
	}
	m.fleet = fleet
	return m.openAgent(name)
}
