package tui

// The Engine, down: what Fleets and a fleet's overview say of it, and the row
// that starts it, first and selected, by the command a person types.

import (
	"fmt"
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
	of        string    // the fleet it started, until the fleets are read again
	said      string    // the fleet told says is running
	running   int       // how many of its agents the first reading that had any did
	again     bool      // it is a restart
	login     bool      // it changes start at login
	reads     string    // the row of This computer it was started to read, "" for none
	ran       elapsed   // how long a fleet's start has run
	starts    string    // the fleet being started, "" for the Engine alone
	ends      int       // how often that fleet's loop had failed, as last read
	failing   bool      // and it failed again while the start runs
	failed    string    // the fleet told says didn't start
	end       *fleetEnd // how a fleet's start ended for each agent
}

// engineMsg is how the Engine's start ended, when, and how long it took.
type engineMsg struct {
	of    string // the fleet it was run for, "" for the Engine alone
	again bool   // it was a restart
	login bool   // it changed start at login
	reads string // the row of This computer it was run to read, "" for none
	did   Did
	at    time.Time
	took  time.Duration
}

// engineLine is the command that starts the Engine: what is shown is what is
// run.
func engineLine() []string { return names.Argv(names.EngineStart) }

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

// onEngine is whether the selected row starts the Engine, or on an overview
// its fleet.
func (m *Model) onEngine() bool {
	at := m.act
	if m.screen == ScreenFleets {
		at = m.sel
	}
	if m.screen == ScreenMac {
		return m.engineRow() == 1 && m.onPick(pickStart)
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
	if _, ok := m.fleetStart(); ok && m.screen == ScreenFleet {
		of = m.fleet
	}
	line, ends := m.topLine(), 0
	if f, ok := m.world.find(of); ok {
		ends = f.Ends
	}
	m.dropTold()
	m.engine = engineStart{doing: true, starts: of, ends: ends}
	run := m.runEngine(engineMsg{of: of}, line)
	if of == "" {
		return run
	}
	return tea.Batch(run, m.engine.ran.count())
}

// runEngine runs line, a start, and hands on how it ended in msg.
func (m *Model) runEngine(msg engineMsg, line []string) tea.Cmd {
	hand, ctx := m.hand, m.ctx
	return func() tea.Msg {
		began := time.Now()
		msg.did = hand.Run(ctx, line)
		msg.at, msg.took = time.Now(), time.Since(began)
		return msg
	}
}

// startedEngine takes how the start ended, and reads the fleets again.
func (m *Model) startedEngine(msg engineMsg) tea.Cmd {
	if msg.of != "" {
		return m.startedFleet(msg)
	}
	if msg.reads != "" {
		return m.startedToRead(msg)
	}
	if msg.login {
		return m.changedLogin(msg.did)
	}
	rest, up := strings.CutPrefix(msg.did.Says, "the Engine is up")
	word, row := names.Last(names.EngineStart), 1
	if msg.again { // its own row is on no other screen
		word, row = names.Last(names.EngineRestart), 0
	}
	switch {
	case msg.did.Unsure:
		m.engine = engineStart{told: "skein can't tell yet whether the Engine " + word + "ed: " + msg.did.Says}
		return m.read(true)
	case !msg.did.OK:
		m.engine = engineStart{told: "The Engine didn't " + word + ": " + msg.did.Says}
		return m.read(true)
	case up && (rest == "" || rest[0] == ':'):
		says := fmt.Sprintf("Engine up in %.1f s.", msg.took.Seconds())
		if was := wasDown(m.world.EngineDownAt, msg.at); was != "" && !msg.again {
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
	m.sel, m.act = max(m.sel-row, 0), max(m.act-row, 0)
	if m.screen == ScreenMac {
		m.macOpening++ // its rows are read again now, and once
		return tea.Batch(m.read(true), m.readMac(m.macOpening))
	}
	return m.read(true)
}

// changedLogin takes how a change of start at login ended, and reads This
// computer again, whose row says what is set.
func (m *Model) changedLogin(did Did) tea.Cmd {
	switch {
	case did.Unsure:
		m.engine = engineStart{told: "skein can't tell yet whether start at login changed: " + did.Says}
	case !did.OK:
		m.engine = engineStart{told: "Start at login didn't change: " + strings.TrimPrefix(did.Says, "start at login was not changed: ")}
	default:
		m.engine = engineStart{told: sentence(did.Says)}
	}
	m.macOpening++
	return m.readMac(m.macOpening)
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
	if m.engine.told != "" && m.engine.reads == "" && (!m.engine.up || m.engineRow() == 0) {
		rows = m.wrap(m.engine.told, false)
	}
	switch {
	case m.engine.doing && (m.engine.again || m.engine.login):
		return append(rows, m.startingRow())
	case m.engineRow() == 0:
		return rows
	case m.engine.doing:
		return append(rows, m.startingRow())
	}
	label := "Start the Engine"
	if len(rows) > 0 {
		label = "Try again"
	}
	rows = append(rows, widgets.PanelRow{Text: label, Sel: sel})
	rows = append(rows, m.typedRows(engineLine())...)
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
	return "The Engine isn't running." + ended + " skein can't tell whether an agent is still open."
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
