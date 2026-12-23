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

// A fleetStart is one way a fleet starts: why it doesn't by itself, "" where
// the panel says so already, the command, what else that does, and how many
// agents it leaves paused where it starts none.
type fleetStart struct {
	paused int
	why    string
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
	case f.Queued > 0 && f.Keeps == KeepsStopped:
		times := strconv.Itoa(f.Ends) + " times"
		if f.Ends == 1 {
			times = "once"
		}
		return fleetStart{
			why:  "Queued agents won't start by themselves: this fleet's ended " + times + ".",
			line: up(),
		}, true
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

// fleetStartRows is why f doesn't start by itself, and the row that starts it
// by s, sel where it is the selected one, with its command and what else that
// does.
func (m *Model) fleetStartRows(f Fleet, s fleetStart, sel bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	if m.engine.told != "" {
		rows = m.wrap(m.engine.told, false)
	}
	if s.why != "" {
		rows = append(rows, m.wrap(s.why, false)...)
	}
	if m.engine.doing {
		return append(rows, widgets.PanelRow{Text: "Starting " + f.Name + "…" + m.engine.ran.words()})
	}
	text := "Start " + f.Name
	if s.paused > 0 {
		text += ", which starts no paused agent"
		rows = append(rows, m.wrap(openCount(s.paused)+" paused. "+startsOne, false)...)
	}
	rows = append(rows, widgets.PanelRow{Text: text, Sel: sel})
	rows = append(rows, m.typedRows(s.line)...)
	if s.also != "" {
		rows = append(rows, m.wrap(s.also, false)...)
	}
	return rows
}

// startedFleet takes how a fleet's start ended, and reads the fleets again:
// until they are read, whether its queued agents start by themselves is
// unread.
func (m *Model) startedFleet(msg engineMsg) tea.Cmd {
	switch {
	case msg.did.Unsure:
		m.engine = engineStart{told: "skein can't tell yet whether " + msg.of + " started: " + msg.did.Says}
		return m.read(true)
	case !msg.did.OK:
		m.engine = engineStart{told: msg.of + " didn't start: " + msg.did.Says}
		return m.read(true)
	}
	m.engine = engineStart{up: true, told: sentence(msg.did.Says), of: msg.of}
	// up's own closing counts what that run started, and names who stays
	// paused; it ends on these words only where it started one
	if strings.HasSuffix(msg.did.Says, "; the roster runs") {
		m.engine.told, m.engine.said = msg.of+" is running.", msg.of
	}
	m.world.Fleets = slices.Clone(m.world.Fleets)
	for i := range m.world.Fleets {
		if m.world.Fleets[i].Name == msg.of {
			m.world.Fleets[i].Keeps = KeepsUnread
		}
	}
	return m.read(true)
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
