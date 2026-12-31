package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
)

// readEvery is how often the counts are read again while the app is open.
const readEvery = 10 * time.Second

// readFor is how long one reading of the world may take before it is given up.
const readFor = 30 * time.Second

// slowAfter is how long the first reading may take before the screen says that
// it is slow and what to do: under the 10 s the list of fleets is waited for.
const slowAfter = 5 * time.Second

// slowStartMsg is slowAfter gone by since the app opened.
type slowStartMsg struct{}

// worldMsg is a world read, and whether it holds the counts.
type worldMsg struct {
	world  World
	counts bool
	once   bool // read between two of the usual readings, so it asks for none after it
}

// readMsg asks for the counts again.
type readMsg struct{}

// read is the command that reads the world through m's source: none where m
// has no source.
func (m *Model) read(counts bool) tea.Cmd {
	src, parent := m.src, m.ctx
	if src == nil || parent == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return worldMsg{world: src(ctx, counts), counts: counts}
	}
}

// readOnce is one reading more, now, for a world skein itself just changed.
func (m *Model) readOnce() tea.Cmd {
	cmd := m.read(true)
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := cmd().(worldMsg)
		msg.once = ok
		return msg
	}
}

// Init asks the terminal for its ground, so the look draws each role's half for
// it, and reads the fleets and the Engine at once, and what happened in the fleet
// it opens on. The frame is drawn meanwhile.
func (m *Model) Init() tea.Cmd {
	slow := tea.Tick(slowAfter, func(time.Time) tea.Msg { return slowStartMsg{} })
	return tea.Batch(tea.RequestBackgroundColor, m.read(false), m.readSince(), slow)
}

// Update takes the terminal's size and ground, the world as read, an error for
// the error line, and does what the keymap says of a key: quits, moves the
// selection, or opens and closes the help overlay. A world without its counts
// asks for them, and one with them asks again after readEvery. A fleet's
// overview left, or the app quit on it, has its last look moved; one opened reads what happened since.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	was, on := m.Fleet(), m.screen
	cmd := m.update(msg)
	m.follow()
	m.sawReady()
	if was != "" && (m.Fleet() != was || m.quitting) {
		if mark := m.mark(was); m.quitting && mark != nil {
			return tea.Sequence(mark, cmd)
		} else if mark != nil {
			cmd = tea.Batch(cmd, mark)
		}
	}
	if m.screen == ScreenFleet && !m.quitting && (on != ScreenFleet || was != m.Fleet()) {
		cmd = tea.Batch(cmd, m.readSince())
	}
	if work := m.readWork(); work != nil && !m.quitting {
		cmd = tea.Batch(cmd, work)
	}
	if soon := m.readSoon(); soon != nil && !m.quitting {
		return tea.Batch(cmd, soon)
	}
	return cmd
}

// sawWorld takes a world read, then reads the counts where it came without
// them, or the next world in a while, and the fleets' warnings beside it.
func (m *Model) sawWorld(msg worldMsg) tea.Cmd {
	m.see(msg.world)
	if msg.once {
		return m.readWarnings()
	}
	if !msg.counts {
		return tea.Batch(m.read(true), m.readWarnings())
	}
	return tea.Batch(tea.Tick(readEvery, func(time.Time) tea.Msg { return readMsg{} }), m.readWarnings())
}

// update is Update on the screen on show.
func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.look.Dark = msg.IsDark()
	case worldMsg:
		return m.sawWorld(msg)
	case slowStartMsg:
		m.slow = !m.seen
	case warnedMsg:
		return m.sawWarnings(msg)
	case readMsg:
		return m.readAgain()
	case agentMsg, agentLogMsg, deedMsg:
		return m.agentSaid(msg)
	case sinceMsg, soonMsg:
		m.seeFleet(msg)
	case runLogMsg:
		m.seeRunLog(msg)
	case editedMsg:
		return m.edited(msg)
	case workMsg:
		m.seeWork(msg)
	case fleetStopMsg:
		return m.stoppedFleet(msg)
	case talkMsg:
		m.seeTalk(msg)
	case engineMsg:
		return m.startedEngine(msg)
	case tickMsg:
		return m.tick(msg)
	case rosterMsg:
		m.seeRoster(msg.roster)
	case macMsg, slowMsg, ranMsg, macTickMsg:
		return m.macSaid(msg)
	case stopReadMsg, stoppedMsg:
		return m.stopSaid(msg)
	case appliedMsg:
		return m.applied(msg)
	case committedMsg:
		m.committed(msg.err)
	case placedMsg, toolsMsg, plannedMsg:
		m.readNewFleet(msg)
	case tea.PasteMsg:
		m.paste(msg.Content)
	case ErrMsg:
		m.failed(msg.Err)
	case tea.KeyPressMsg:
		return m.key(msg)
	case holdMsg, didMsg:
		return m.startSaid(msg)
	case enteredMsg:
		return m.entered(msg)
	}
	return nil
}

// seeFleet takes what was read of one fleet, where that fleet is still the one
// it is read for.
func (m *Model) seeFleet(msg tea.Msg) {
	switch msg := msg.(type) {
	case sinceMsg:
		if msg.since.Fleet == m.Fleet() {
			m.since = msg.since
		}
	case soonMsg:
		if msg.fleet == m.soon.fleet {
			m.soon = soonRead(msg)
		}
	}
}

// failed is what the key bar says went wrong, nothing where err is nil.
func (m *Model) failed(err error) {
	m.err = ""
	if err != nil {
		m.err = err.Error()
	}
}

// readAgain reads the world again, and what the screen on show reads beside it.
func (m *Model) readAgain() tea.Cmd {
	switch m.screen {
	case ScreenStart, ScreenAgents:
		return tea.Batch(m.read(true), m.readRoster())
	case ScreenStarting:
		return tea.Batch(m.read(true), m.readRoster(), m.readSession())
	case ScreenAgent:
		return tea.Batch(m.read(true), m.readAgent())
	default:
		return tea.Batch(m.read(true), m.readSince())
	}
}

// stopSaid takes what an Engine's stop would do, or how it ended.
func (m *Model) stopSaid(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case stopReadMsg:
		return m.seeStop(msg)
	case stoppedMsg:
		return m.ranStop(msg)
	}
	return nil
}

// startSaid takes what one agent's start would meet, or how a step of it ended.
func (m *Model) startSaid(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case holdMsg:
		return m.seeHold(msg)
	case didMsg:
		return m.did(msg)
	}
	return nil
}

// macSaid takes what was read for This computer.
func (m *Model) macSaid(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case macMsg:
		return m.seeMac(msg)
	case ranMsg:
		return m.ranOnPage(msg)
	case slowMsg:
		m.macSlow[msg.page] = slowRead{lines: msg.lines}
	case macTickMsg:
		return m.readMac(msg.opening)
	}
	return nil
}

// key takes a key press: a screen being typed into takes it as text, and any
// other as the keymap says.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	if m.finding && !m.help {
		return m.findKey(msg)
	}
	if m.screen == ScreenStop && m.stop.typing {
		return m.stopKey(msg)
	}
	if m.screen == ScreenAgent && m.one.typing {
		return m.noteKey(msg)
	}
	a := keys.Lookup(msg.String(), m.scopes()...)
	if m.screen == ScreenStart && !m.help && m.startKey(a, msg) {
		return nil
	}
	if m.screen == ScreenNewFleet && !m.help {
		if cmd, took := m.newFleetKey(a, msg); took {
			return cmd
		}
	}
	return m.press(a)
}

// press does what action a says on the screen on show.
func (m *Model) press(a keys.Action) tea.Cmd {
	switch a {
	case keys.Quit:
		m.quitting = true
		return tea.Quit
	case keys.ToggleHelp:
		m.help = !m.help
	case keys.CloseHelp:
		m.help = false
	case keys.Down, keys.Up:
		m.move(a)
	case keys.Left, keys.Right:
		if m.screen == ScreenAgents {
			m.foldTeam(a == keys.Left)
		} else if a == keys.Left {
			m.tab(-1)
		} else {
			m.tab(1)
		}
	case keys.Open:
		return m.open()
	case keys.Back:
		if m.screen == ScreenStarting {
			return m.leaveRun()
		}
		if m.screen == ScreenStop {
			return m.leaveStop()
		}
		m.back()
	case keys.OpenMac:
		return m.openMac()
	case keys.NewFleet:
		return m.openNewFleet()
	case keys.Find:
		m.startFind()
	case keys.None, keys.Park, keys.Job, keys.CloseFind, keys.Backspace, keys.Next, keys.NextField, keys.Edit, keys.Home, keys.End, keys.Clear:
		// no screen yet takes a park or a job, and a filter and the new-fleet
		// steps take their own
	}
	return nil
}

// move moves the selection of the screen on show by one row.
func (m *Model) move(a keys.Action) {
	switch m.screen {
	case ScreenStart:
		m.pickSel = keys.Selection{Row: m.pickSel}.Move(a, len(m.shown()), 1).Row
	case ScreenStarting:
		m.run.sel = keys.Selection{Row: m.run.sel}.Move(a, m.runRows(), 1).Row
	case ScreenFleet:
		m.act, m.placed = keys.Selection{Row: m.act}.Move(a, m.acts(), 1).Row, true
		if m.engine.end != nil {
			m.engine.end.moved = true
		}
	case ScreenFleets:
		m.sel, m.placed = keys.Selection{Row: m.sel}.Move(a, len(m.picks()), 1).Row, true
	case ScreenMac:
		m.moveMac(a)
	case ScreenAgents:
		m.moveAgent(a)
	case ScreenAgent:
		rows := m.agentRows()
		if len(rows) > 0 {
			m.one.sel = rows[keys.Selection{Row: m.agentAt(rows)}.Move(a, len(rows), 1).Row].act
		}
	case ScreenStop:
		m.stop.sel = keys.Selection{Row: m.stop.sel}.Move(a, m.stopRows(), 1).Row
	case ScreenCommands:
		m.moveCommands(a)
	case ScreenSettings, ScreenRunLog:
		m.moveRead(a)
	case ScreenNewFleet:
	}
}

// open is ↵: on Fleets the selected row's fleet, for a need its agent's own
// screen, or its row on the fleet's where it has none, or This computer for a
// need of no fleet; on an overview the screen its selected action opens; on Start it
// starts the agent picked, and where a guard holds that, what the row says.
func (m *Model) open() tea.Cmd {
	switch m.screen {
	case ScreenFleets:
		return m.openOnFleets()
	case ScreenFleet:
		return m.openOnFleet()
	case ScreenAgents:
		return m.openFromTree()
	case ScreenAgent:
		return m.chooseAct()
	case ScreenStart:
		if m.canAct() {
			return m.ask(m.picked())
		}
	case ScreenStarting:
		return m.choose()
	case ScreenStop:
		return m.chooseStop()
	case ScreenMac:
		return m.openOnMac()
	case ScreenSettings:
		return m.openSetting()
	case ScreenNewFleet, ScreenCommands, ScreenRunLog:
	}
	return nil
}

// openOnFleet is ↵ on a fleet's overview.
func (m *Model) openOnFleet() tea.Cmd {
	if m.onEngine() {
		return m.startEngine()
	}
	if cmd, ok := m.openEnd(); ok {
		return cmd
	}
	if _, ok := m.needAt(); ok {
		return m.openNeed()
	}
	to, ok := m.opens()
	if !ok {
		return nil
	}
	switch to {
	case ScreenStart:
		return m.openStart(m.fleet)
	case ScreenAgents:
		return m.openAgents(m.fleet)
	case ScreenSettings:
		m.openSettings()
	case ScreenRunLog:
		return m.openRunLog()
	case ScreenMac:
		return m.openMacPage(macEngine)
	case ScreenAgent:
		on, _ := m.overOn()
		return m.openAgentIn(m.fleet, on.run)
	default: // no row of an overview opens another screen
	}
	return nil
}

// openOnFleets is ↵ on Fleets.
func (m *Model) openOnFleets() tea.Cmd {
	if m.onEngine() {
		return m.startEngine()
	}
	if m.onNew() {
		return m.openNewFleet()
	}
	if m.onAdd() {
		m.openAddFleet()
		return nil
	}
	if m.onCommands() {
		m.screen, m.commandsTop = ScreenCommands, 0
		return nil
	}
	if n, ok := m.needPicked(); ok && m.hasScreen(n) {
		return m.openAgentIn(n.Fleet, n.Agent)
	}
	if f, ok := m.selected(); ok {
		on := m.selKey()
		m.openFleet(f.Name)
		m.actOnNeed(on)
	} else if len(m.picks()) > 0 {
		return m.openMac()
	}
	return nil
}

// openOnMac is ↵ on This computer and on a page of it.
func (m *Model) openOnMac() tea.Cmd {
	if m.onEngine() {
		return m.startEngine()
	}
	if m.onStop() {
		return m.openStop()
	}
	if m.onPick(pickRestart) {
		return m.restartEngine()
	}
	if m.onPick(pickLogin) {
		return m.changeLogin()
	}
	if m.onPick(pickKeep) {
		m.macPage, m.macTop, m.macPick = "", 0, ""
		return nil
	}
	if line := m.runsOn(); line != nil {
		return m.runOnPage(line)
	}
	if to := m.macOpensOn(); to != "" {
		m.openSub(to)
		return nil
	}
	if on := m.macPageOn(); on != "" {
		m.macPage, m.macTop, m.macPick = on, 0, ""
		return m.readSlow()
	} else if on := m.macStartsOn(); on != "" {
		return m.startToRead(on)
	}
	return nil
}
