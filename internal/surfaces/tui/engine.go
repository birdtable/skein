package tui

// The Engine, down: what Fleets and a fleet's overview say of it, and the row
// that starts it, first and selected, by the command a person types.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// engineStart is the Engine's start from Fleets or an overview: whether it runs now,
// and how the last one ended, said until that screen is left. up is that it
// ended with the Engine up.
type engineStart struct {
	doing, up bool
	told      string
}

// engineMsg is how the Engine's start ended, when, and how long it took.
type engineMsg struct {
	of   string // the fleet it was run for, "" for the Engine alone
	did  Did
	at   time.Time
	took time.Duration
}

// flagApply is the flag that makes a command do what it said it would (R1).
const flagApply = "--apply"

// engineLine is the command that starts the Engine: what is shown is what is
// run.
func engineLine() []string { return []string{names.Engine, names.Start, flagApply} }

// engineRow is 1 where the first row starts the Engine, else 0: how many rows
// are above what needs you, on Fleets and on an overview. An Engine at rest
// has none, since starting an agent starts it, and neither has one until what
// runs was read.
func (m *Model) engineRow() int {
	if m.world.Engine == EngineDown && !m.world.atRest() && !m.world.counting() {
		return 1
	}
	return 0
}

// stuck is whether the overview on show opens on the row that starts its
// fleet's queued agents, which skein has stopped starting. With the Engine
// down its own row comes first, and does the same.
func (m *Model) stuck() bool {
	f, ok := m.world.find(m.fleet)
	return ok && m.engineRow() == 0 && f.stuck()
}

// topRow is how many rows of an overview select above what needs you: the
// Engine's start, or the fleet's.
func (m *Model) topRow() int {
	if m.stuck() {
		return 1
	}
	return m.engineRow()
}

// topLine is the command the overview's first row runs: a stopped fleet starts
// again only with the Engine.
func (m *Model) topLine() []string {
	if m.screen == ScreenFleet && m.stuck() {
		return []string{names.Engine, names.Restart, flagApply}
	}
	return engineLine()
}

// stuckRows is f's queued agents that skein has stopped starting, and the row
// that starts them, sel where it is the selected one, with its command and
// what else that does.
func (m *Model) stuckRows(f Fleet, sel bool) []widgets.PanelRow {
	times := strconv.Itoa(f.Ends) + " times"
	if f.Ends == 1 {
		times = "once"
	}
	var rows []widgets.PanelRow
	if m.engine.told != "" {
		rows = m.wrap(m.engine.told, false)
	}
	rows = append(rows, m.wrap("Queued agents won't start by themselves: this fleet's ended "+times+".", false)...)
	if m.engine.doing {
		return append(rows, widgets.PanelRow{Text: "Starting " + f.Name + "…"})
	}
	rows = append(rows, widgets.PanelRow{Text: "Start " + f.Name, Sel: sel})
	rows = append(rows, m.wrap("$ "+asTyped(m.topLine()), true)...)
	return append(rows, m.wrap("It restarts the Engine, which starts the queued agents of every fleet.", false)...)
}

// onEngine is whether the selected row starts the Engine, or on an overview
// its stopped fleet.
func (m *Model) onEngine() bool {
	at := m.act
	if m.screen == ScreenFleets {
		at = m.sel
	}
	if m.screen == ScreenMac {
		return m.engineRow() == 1 && m.pageOn()
	}
	if m.screen == ScreenFleet {
		return m.topRow() == 1 && at == 0
	}
	return m.screen == ScreenFleets && m.engineRow() == 1 && at == 0
}

// canStartEngine is whether ↵ starts the Engine now: a person's app, on its
// row, with no start under way.
func (m *Model) canStartEngine() bool {
	return m.onEngine() && m.hand != nil && m.ctx != nil && !m.engine.doing
}

// startEngine runs the Engine's start, nil where it can't.
func (m *Model) startEngine() tea.Cmd {
	if !m.canStartEngine() {
		return nil
	}
	of := ""
	if m.screen == ScreenFleet && m.stuck() {
		of = m.fleet
	}
	m.engine = engineStart{doing: true}
	hand, ctx, line := m.hand, m.ctx, m.topLine()
	return func() tea.Msg {
		began := time.Now()
		did := hand.Run(ctx, line)
		return engineMsg{of: of, did: did, at: time.Now(), took: time.Since(began)}
	}
}

// startedEngine takes how the start ended, and reads the fleets again.
func (m *Model) startedEngine(msg engineMsg) tea.Cmd {
	if msg.of != "" {
		return m.startedFleet(msg)
	}
	rest, up := strings.CutPrefix(msg.did.Says, "the Engine is up")
	switch {
	case msg.did.Unsure:
		m.engine = engineStart{told: "skein can't tell yet whether the Engine started: " + msg.did.Says}
		return m.read(true)
	case !msg.did.OK:
		m.engine = engineStart{told: "The Engine didn't start: " + msg.did.Says}
		return m.read(true)
	case up && (rest == "" || rest[0] == ':'):
		says := fmt.Sprintf("Engine up in %.1f s.", msg.took.Seconds())
		if was := wasDown(m.world.EngineDownAt, msg.at); was != "" {
			says += " " + was
		}
		if fleets := strings.TrimPrefix(rest, ": "); fleets != "" {
			says += " " + fleets + "."
		}
		m.engine = engineStart{up: true, told: says}
	default:
		m.engine = engineStart{up: true, told: sentence(msg.did.Says)}
	}
	m.world.Engine = EngineUp // until the next reading says for itself
	m.sel, m.act = max(m.sel-1, 0), max(m.act-1, 0)
	if m.screen == ScreenMac {
		m.macOpening++ // its rows are read again now, and once
		return tea.Batch(m.read(true), m.readMac(m.macOpening))
	}
	return m.read(true)
}

// startedFleet takes how the start of a fleet skein had stopped starting
// ended, and reads the fleets again: until they are read, whether its queued
// agents start by themselves is unread.
func (m *Model) startedFleet(msg engineMsg) tea.Cmd {
	switch {
	case msg.did.Unsure:
		m.engine = engineStart{told: "skein can't tell yet whether " + msg.of + " started: " + msg.did.Says}
		return m.read(true)
	case !msg.did.OK:
		m.engine = engineStart{told: msg.of + " didn't start: " + msg.did.Says}
		return m.read(true)
	}
	m.engine = engineStart{up: true, told: sentence(msg.did.Says)}
	m.world.Fleets = slices.Clone(m.world.Fleets)
	for i := range m.world.Fleets {
		if m.world.Fleets[i].Name == msg.of {
			m.world.Fleets[i].Keeps = KeepsUnread
		}
	}
	return m.read(true)
}

// wasDown is how long the Engine that stopped at from was down, up again at
// to: "" where no time it stopped is known.
func wasDown(from, to time.Time) string {
	if from.IsZero() || !from.Before(to) {
		return ""
	}
	from, to = from.Local(), to.Local()
	if from.Format(time.DateOnly) == to.Format(time.DateOnly) {
		return "It was down " + from.Format("15:04") + "–" + to.Format("15:04") + "."
	}
	return "It was down from " + from.Format("2 Jan 15:04") + " to " + to.Format("15:04") + "."
}

// engineRows is the first rows of Fleets and of an overview: how the Engine's
// start ended, and while it is down the row that starts it, sel where that is
// the selected one, and under it the command it runs and what its being down
// stops.
func (m *Model) engineRows(sel bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	if m.engine.told != "" && (!m.engine.up || m.engineRow() == 0) {
		rows = m.wrap(m.engine.told, false)
	}
	switch {
	case m.engineRow() == 0:
		return rows
	case m.engine.doing:
		return append(rows, widgets.PanelRow{Text: "Starting the Engine…"})
	}
	label := "Start the Engine"
	if len(rows) > 0 {
		label = "Try again"
	}
	rows = append(rows, widgets.PanelRow{Text: label, Sel: sel})
	rows = append(rows, m.wrap("$ "+asTyped(engineLine()), true)...)
	return append(rows, m.wrap(m.world.engineDown(), false)...)
}

// engineDown is what the Engine's being down stops: with agents open every
// tool call of theirs, and where that was not read, that.
func (w World) engineDown() string {
	ended := ""
	if w.EngineEnded != "" {
		ended = " " + w.EngineEnded
	}
	if n := w.open(); n > 0 {
		return "The Engine is down." + ended + " Until it's back, every tool call " + openAgents(n) + " makes is refused and no note reaches them."
	}
	return "The Engine isn't running." + ended + " Whether any agent is open is unread."
}

// openAgents is n open agents, before a verb of one.
func openAgents(n int) string {
	if n == 1 {
		return "the 1 open agent"
	}
	return "any of the " + strconv.Itoa(n) + " open agents"
}

// counting is whether what runs is still being read.
func (w World) counting() bool { return !w.Counted && w.Unread == "" }

// atRest is whether the Engine is down with every agent of every fleet read
// and none open, which is no fault; one nobody read keeps it from being said
// (R5).
func (w World) atRest() bool {
	if w.Engine != EngineDown || w.Unread != "" || !w.Counted {
		return false
	}
	for _, f := range w.Fleets {
		if !f.Read || f.Unread > 0 || f.Running > 0 {
			return false
		}
	}
	return true
}
