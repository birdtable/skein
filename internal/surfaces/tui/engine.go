package tui

// The Engine, down: what a fleet's overview says of it, and the row that
// starts it, first and selected, by the command a person types.

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// engineStart is the Engine's start from the overview: whether it runs now,
// and how the last one ended, said until that overview is left. up is that it
// ended with the Engine up.
type engineStart struct {
	doing, up bool
	told      string
}

// engineMsg is how the Engine's start ended, and how long it took.
type engineMsg struct {
	did  Did
	took time.Duration
}

// engineLine is the command that starts the Engine: what is shown is what is
// run.
func engineLine() []string { return []string{names.Engine, names.Start, "--apply"} }

// engineRow is 1 where the overview's first row starts the Engine, else 0:
// how many rows are above its needs.
func (m *Model) engineRow() int {
	if _, ok := m.world.find(m.fleet); ok && m.world.Engine == EngineDown {
		return 1
	}
	return 0
}

// onEngine is whether the overview's selected row starts the Engine.
func (m *Model) onEngine() bool {
	return m.screen == ScreenFleet && m.engineRow() == 1 && m.act == 0
}

// canStartEngine is whether ↵ starts the Engine now: a person's app, on its
// row, with no start under way.
func (m *Model) canStartEngine() bool {
	return m.onEngine() && m.hand != nil && m.ctx != nil && !m.engine.doing
}

// startEngine runs the Engine's start.
func (m *Model) startEngine() tea.Cmd {
	m.engine = engineStart{doing: true}
	hand, ctx := m.hand, m.ctx
	return func() tea.Msg {
		began := time.Now()
		did := hand.Run(ctx, engineLine())
		return engineMsg{did: did, took: time.Since(began)}
	}
}

// startedEngine takes how the start ended, and reads the fleets again.
func (m *Model) startedEngine(msg engineMsg) tea.Cmd {
	rest, up := strings.CutPrefix(msg.did.Says, "the Engine is up")
	switch {
	case !msg.did.OK:
		m.engine = engineStart{told: "The Engine didn't start: " + msg.did.Says}
	case up && (rest == "" || rest[0] == ':'):
		m.engine = engineStart{up: true, told: fmt.Sprintf("Engine up in %.1f s%s.", msg.took.Seconds(), rest)}
	default:
		m.engine = engineStart{up: true, told: sentence(msg.did.Says)}
	}
	if m.engine.up {
		m.world.Engine = EngineUp // until the next reading says for itself
	}
	return m.read(true)
}

// engineRows is the overview's rows on the Engine: how its start ended, and
// while it is down what that stops, the row that starts it and the command
// that row runs. Down with no agent open is how it rests, and no fault.
func (m *Model) engineRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	if m.engine.told != "" && (!m.engine.up || m.engineRow() == 0) {
		rows = m.wrap(m.engine.told, false)
	}
	if m.engineRow() == 0 {
		return rows
	}
	if m.engine.doing {
		return append(rows, widgets.PanelRow{Text: "Starting the Engine…"})
	}
	says := "The Engine is down. Until it's back every tool call an agent makes is refused, and notes to agents are held."
	if n := m.world.open(); n > 0 {
		says = "The Engine is down. " + agentsOpen(n) + " still open: until it's back every tool call they make is refused, and notes to them are held."
	} else if m.world.allRead() {
		says = "The Engine isn't running, and no agent is. That is how it rests."
	}
	rows = append(rows, m.wrap(says, false)...)
	rows = append(rows, widgets.PanelRow{Text: "Start the Engine", Sel: m.act == 0})
	return append(rows, m.wrap("$ "+asTyped(engineLine()), true)...)
}

// allRead is whether every agent of every fleet was read, so that none open
// is a count and not a gap (R5).
func (w World) allRead() bool {
	if w.Unread != "" || !w.Counted {
		return false
	}
	for _, f := range w.Fleets {
		if !f.Read || f.Unread > 0 {
			return false
		}
	}
	return true
}
