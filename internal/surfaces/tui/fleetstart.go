package tui

// The whole fleet's start: the overview's first row, selected, where its
// queued agents don't start by themselves or none of its agents runs. Only a
// queue skein stopped starting is said to need it.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A fleetStart is one way a fleet starts: the command, what else that does, and
// how many agents it leaves paused where it starts none.
type fleetStart struct {
	paused int
	line   []string
	also   string
}

// fleetStart is how the fleet whose overview is on show starts, and false
// where it needs no start, its counts are unread, or one just ended and the
// fleets are not read again. With the Engine down its own row comes first.
func (m *Model) fleetStart() (fleetStart, bool) {
	f, ok := m.world.find(m.fleet)
	if !ok || !f.Read || m.engineRow() == 1 || m.engine.of == f.Name {
		return fleetStart{}, false
	}
	up := func() []string {
		line := names.Argv(names.Up)
		if !f.Here { // in the fleet's own folder skein names that fleet already
			line = append(line, "--fleet", f.Name)
		}
		return line
	}
	switch {
	case m.engine.doing && m.engine.starts == f.Name: // said until it ends, whatever is read meanwhile
		return fleetStart{line: up()}, true
	case f.Queued > 0 && f.Keeps == KeepsNot:
		return fleetStart{
			line: up(),
			also: "From then on skein starts them by itself.",
		}, true
	case f.Agents > 0 && f.Running == 0 && f.Unread == 0:
		return fleetStart{line: up(), paused: f.OnlyPaused}, true
	}
	return fleetStart{}, false
}

// loopFailed is how many times what starts f's agents failed, and where the
// reason is.
func (f Fleet) loopFailed() string {
	times := "once"
	if f.Ends != 1 {
		times = strconv.Itoa(f.Ends) + " times"
	}
	return f.Name + "'s loop failed " + times + ". Its Engine log says why."
}

// queueStopped is whether skein stopped starting f's agents: it starts them again
// once the Engine is started again, whose page says why, or the fleet is.
func (m *Model) queueStopped(f Fleet) bool {
	return f.Read && f.Keeps == KeepsStopped && m.engineRow() == 0 && !m.engine.doing
}

// stoppedSays is why f's agents wait for a person to start them.
func (m *Model) stoppedSays(f Fleet) string {
	when := ""
	if !f.StoppedAt.IsZero() {
		when = " at " + lookedAt(f.StoppedAt, m.world.At)
	}
	times := "once"
	if f.Ends != 1 {
		times = strconv.Itoa(f.Ends) + " times"
	}
	who := "No agent will start by itself"
	if f.Queued > 0 {
		who = "Queued agents won't start by themselves"
	}
	return who + ": " + f.Name + "'s queue stopped" + when + ", after its agents ended " + times + ". " + macTitle + " › Engine says why."
}

// startsOne is what brings a paused agent back.
var startsOne = names.Expand(names.Tool+" {start} NAME") + " starts one." //nolint:gochecknoglobals // a fixed sentence

// topRow is how many rows of an overview select above what needs you: the
// Engine's start, or the fleet's.
func (m *Model) topRow() int {
	if _, ok := m.fleetStart(); ok {
		return 1
	}
	return m.engineRow()
}

// topLine is the command the first row runs.
func (m *Model) topLine() []string {
	if s, ok := m.fleetStart(); ok && m.screen == ScreenFleet {
		return s.line
	}
	return engineLine()
}

// fleetStartRows is how the last start of f ended, and the row that starts it
// by s, sel where it is the selected one, with what else that does.
func (m *Model) fleetStartRows(f Fleet, s fleetStart, sel bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	if m.engine.told != "" && m.endOn(f) == nil { // the end is said agent by agent
		rows = m.wrap(m.engine.told, false)
	}
	if m.engine.doing {
		rows = append(rows, widgets.PanelRow{Text: "Starting " + f.Name + "…" + m.engine.ran.words()})
		if m.engine.failing {
			rows = append(rows, m.wrap(f.loopFailed(), false)...)
		}
		return rows
	}
	text := "Start " + f.Name
	if s.paused > 0 {
		text += ", which starts no paused agent"
		if !strings.Contains(m.engine.told, strings.TrimSuffix(startsOne, ".")) { // the start that just ended said it
			rows = append(rows, m.wrap(openCount(s.paused)+" paused. "+startsOne, false)...)
		}
	}
	rows = append(rows, widgets.PanelRow{Text: text, Sel: sel})
	if s.also != "" {
		rows = append(rows, m.wrap(s.also, false)...)
	}
	return rows
}

// startedFleet takes how a fleet's start ended, and reads the fleets again:
// until they are read, whether its queued agents start by themselves is
// unread.
func (m *Model) startedFleet(msg engineMsg) tea.Cmd {
	end := m.endedFor(msg)
	switch {
	case msg.did.Unsure:
		m.engine = engineStart{told: "skein can't tell yet whether " + msg.of + " started: " + msg.did.Says}
		return m.read(true)
	case !msg.did.OK && end == nil:
		m.engine = engineStart{told: msg.of + " didn't start: " + msg.did.Says, failed: msg.of}
		return m.read(true)
	}
	m.engine = engineStart{up: true, told: sentence(msg.did.Says), of: msg.of, end: end}
	// up's own closing counts what that run started, and names who stays
	// paused; it ends on these words only where it started one
	if end == nil && strings.HasSuffix(msg.did.Says, "; the roster runs") {
		m.engine.told, m.engine.said = msg.of+" is running.", msg.of
	}
	m.world.Fleets = slices.Clone(m.world.Fleets)
	for i := range m.world.Fleets {
		if m.world.Fleets[i].Name == msg.of {
			m.world.Fleets[i].Keeps = KeepsUnread
		}
	}
	if end != nil {
		return tea.Batch(m.read(true), m.readTalk(end))
	}
	return m.read(true)
}

// seeLoop takes how often the loop of the fleet being started has failed: a
// count that moved while the start runs is this start's own failure.
func (m *Model) seeLoop() {
	f, ok := m.world.find(m.engine.starts)
	if !m.engine.doing || !ok || f.Keeps != KeepsYes && f.Keeps != KeepsStopped {
		return // an unread count is no count (R5)
	}
	if f.Ends != m.engine.ends {
		m.engine.ends, m.engine.failing = f.Ends, f.Ends > 0
	}
}

// dropFailed takes back that a fleet didn't start once it runs and skein
// starts its agents.
func (m *Model) dropFailed() {
	if f, ok := m.world.find(m.engine.failed); ok && f.Read && f.Running > 0 && f.Keeps == KeepsYes {
		m.engine.told, m.engine.failed = "", ""
	}
}

// dropTold forgets how the acts before this one ended: their words are about
// agents as they were then. One still under way is kept.
func (m *Model) dropTold() {
	if !m.engine.doing {
		m.engine = engineStart{of: m.engine.of}
	}
	if m.run.ended() {
		m.run = starting{asked: m.run.asked}
	}
	m.dropStop()
	m.sawDeed()
}

// dropRunning takes back that a started fleet is running once a reading has
// another count of its running agents than the first that had any.
func (m *Model) dropRunning() {
	f, ok := m.world.find(m.engine.said)
	switch {
	case m.engine.said == "" || !ok || !f.Read:
	case m.engine.running == 0:
		m.engine.running = f.Running
	case f.Running != m.engine.running:
		m.engine.told, m.engine.said, m.engine.running = "", "", 0
	}
}
