package tui

import (
	"context"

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

// needVerb is what ↵ does on the overview's selected need, "" for nothing: one
// that goes into a session only where this app can take a person there.
func (m *Model) needVerb() string {
	n, ok := m.needAt()
	if !ok {
		return ""
	}
	_, can := m.hand.(Enterer)
	switch {
	case n.Verb == VerbOpen && m.agentSrc == nil,
		!can && (n.Verb == VerbAnswer || n.Verb == VerbTalk):
		return ""
	}
	return n.Verb
}

// needTyped is the command a person types for the overview's selected need,
// "" where the need has none of its own.
func (m *Model) needTyped() string {
	n, ok := m.needAt()
	if !ok || n.Verb != VerbAnswer && n.Verb != VerbTalk {
		return ""
	}
	line := names.Argv(names.Open, n.Agent)
	// in the fleet's own folder skein names that fleet already
	if f, ok := m.world.find(m.fleet); !ok || !f.Here {
		line = append(line, "--fleet", m.fleet)
	}
	return asTyped(line)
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
		return m.openAgent(n.Agent)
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

// openNeedsAgent is ↵ on a need of Fleets: straight on to its agent's screen,
// which esc leaves for Fleets. A need of no agent has no verb, and stays on
// its fleet's overview.
func (m *Model) openNeedsAgent() tea.Cmd {
	n, ok := m.needAt()
	if !ok || n.Verb == "" || m.agentSrc == nil {
		return nil
	}
	cmd := m.openAgent(n.Agent)
	m.one.from = ScreenFleets
	return cmd
}
