// Package tui is skein's terminal app: one full-screen program whose root model holds
// the world it read, the screen on show, the terminal's size and an error line, and
// draws them in the app's frame: the brand line, the tabs, one panel and the key bar.
// It reads through the Source it is handed. Its colours are the widgets' Look, so it
// names none, and the hook links none of it.
package tui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Screen is one of the app's screens.
type Screen int

// The screens: Fleets, every fleet skein knows, one fleet's overview, This
// computer: the Engine, the accounts, the disk and the job slots, the Start
// screen, which picks one of a fleet's agents to start, the new-fleet steps,
// one start from ↵ to its end, with what holds it, the Engine's stop, one
// fleet's agents as a tree, one agent, every command, a fleet's settings and
// its run log.
const (
	ScreenFleets Screen = iota
	ScreenFleet
	ScreenMac
	ScreenStart
	ScreenNewFleet
	ScreenStarting
	ScreenStop
	ScreenAgents
	ScreenAgent
	ScreenCommands
	ScreenSettings
	ScreenRunLog
)

// Model is the root model. It holds the world, the screen on show, the
// terminal's size and the error line, and is driven as go-console's uitest
// drives a model: Update returns only a command, and View the frame as text.
type Model struct {
	look            widgets.Look
	src             Source
	ctx             context.Context // what every reading of src is under
	world           World
	screen          Screen
	width, height   int
	err             string
	help            bool   // the help overlay is open
	sel             int    // the selected row of the screen's rows that act
	placed          bool   // the selection is the person's, or was put on a world with its counts
	act             int    // the selected row of the overview: its needs, then its actions
	seen            bool   // a world was read: until then the Engine is not named
	slow            bool   // the first reading has taken longer than it should
	fleet           string // the fleet on show on ScreenFleet, ScreenStart and ScreenStarting
	openHere        bool   // the first world opens on this folder's fleet
	told            bool   // Fleets said what a fleet is, and the person has moved on
	finding         bool   // the filter over every fleet's agents is open
	query           string
	hit             int                 // the selected hit of the filter
	opened          *Hit                // the agent whose start a person opened from its screen
	openedRuns      bool                // the start screen read it as running, so its fleet says so
	pickNext        string              // the agent the start screen opens on, once read
	warned          map[string][]string // each fleet's warnings a person has seen
	warnSrc         WarnSource
	warns           map[string]SettingsRead // each fleet's warnings, as last read
	warning         bool                    // a reading of the warnings is out
	macSrc          MacSource
	macRead         []MacRow            // the This computer screen, as last read
	macSel          string              // the row of This computer selected, by name
	macPage         string              // the row whose page is open, "" for the rows
	macTop          int                 // how many lines of that page are scrolled past
	macSub          string              // the pages opened from that page, one from another, "" for none
	macSlow         map[string]slowRead // what each page read for itself, by its name
	macRun          pageRun             // a page's command, and how the last ended
	macPick         string              // what is chosen on that page, "" for its first
	macOpening      int                 // counts the times This computer was opened
	commands        []Command           // what skein does when typed, as Every command lists it
	commandsTop     int                 // how many of its rows are scrolled past
	soonSrc         SoonSource
	soon            soonRead // who a start of the fleet on show brings up
	setting         settingsView
	workSrc         WorkSource
	work            workRead  // what of its agents' work is not saved
	standsDown      fleetStop // the last stop of a fleet
	following       following // the fleet's start under way
	logSrc          LogSource
	runLog          runLogRead // the run log on show
	readTop         int        // how many rows of it, or of the settings, are scrolled past
	rosterSrc       RosterSource
	roster          Roster      // the fleet of the Start and Agents screens, as read
	agents          treeView    // what is selected and folded on the Agents screen
	startOpenedFrom Screen      // the screen esc on the Start screen goes back to
	filter          string      // what was typed on the Start screen
	pickSel         int         // the selected row of the Start screen's agents, -1 for none
	maker           FleetMaker  // makes a new fleet; nil, n does nothing
	nf              newFleet    // the new-fleet steps, while they are on show
	made            []madeFleet // the fleets written since the app opened
	hand            Hand        // starts and pauses agents; nil, the app shows the line and runs nothing
	engine          engineStart // the Engine's start, asked for from an overview
	run             starting    // the start asked for, from ↵ to its end
	stop            stopping    // the Engine's stop asked for, from ↵ to its end
	looks           Looks       // reads and moves the last look; empty, the app says nothing of it
	quitting        bool        // q was pressed: the program is on its way out
	since           Since       // what happened in the fleet on show since then, as last read

	// takes hands the terminal over for a visit to a session: bubbletea's Exec.
	takes    func(tea.ExecCommand, tea.ExecCallback) tea.Cmd
	agentSrc AgentSource
	one      agentPage // the agent on show on ScreenAgent
	deed     deed      // the last act on an agent, from ↵ to its end
}

// New is the root model, drawn in look, on the Fleets screen, reading nothing
// and with no size until the terminal says one.
func New(look widgets.Look) *Model {
	return &Model{look: look, screen: ScreenFleets, takes: tea.Exec}
}

// OpenHere is m opening on this folder's fleet, where the first world it
// sees has one, and on Fleets where it has none.
func (m *Model) OpenHere() *Model {
	m.openHere = true
	return m
}

// Reading is m reading its world through src, each reading under ctx.
func (m *Model) Reading(ctx context.Context, src Source) *Model {
	m.src, m.ctx = src, ctx
	return m
}

// Naming is m naming version, this skein's, on its brand line from its first
// frame on, before it read anything.
func (m *Model) Naming(version string) *Model {
	m.world.Version = version
	return m
}

// Picking is m reading a fleet's agents through src when its Start screen
// opens, under the context Reading gave.
func (m *Model) Picking(src RosterSource) *Model {
	m.rosterSrc = src
	return m
}

// Showing is m showing w, as read: for a test.
func (m *Model) Showing(w World) *Model {
	m.see(w)
	return m
}

// see takes w as the world: the selection stays on the row it was on. Until a
// person moves it, it opens on the oldest need, which the first world with its
// counts says, else on this folder's fleet, the first listed.
func (m *Model) see(w World) {
	was, fresh := m.selKey(), !m.placed
	on, _ := m.overKept()
	w.Fleets = inOrder(w.Fleets)
	m.world, m.seen, m.slow, m.engine.of = w, true, false, ""
	m.oneReading()
	m.keepWarnings()
	m.dropRunning()
	m.dropFailed()
	m.seeLoop()
	m.ranAnyway()
	switch at := slices.IndexFunc(m.picks(), func(p pick) bool { return m.keyOf(p) == was }); {
	case !m.placed:
		m.sel, m.placed = 0, w.Counted
	case at >= 0:
		m.sel = at
	}
	m.sel = min(max(m.sel, 0), max(len(m.picks())-1, 0))
	if at := m.overFind(on); fresh || m.engine.end != nil && !m.engine.end.moved {
		m.act = 0
	} else if at >= 0 {
		m.act = at
	}
	m.act = min(max(m.act, 0), max(m.acts()-1, 0))
	if p, ok := m.overKept(); ok && p.act.stops && !on.act.stops {
		m.act = 0 // the row under the selection went: never onto the one that stops the fleet
	}
	if m.openHere {
		m.openHere = false
		for _, f := range w.Fleets {
			if f.Here && m.screen == ScreenFleets { // a person who went elsewhere meanwhile stays there
				m.screen, m.fleet = ScreenFleet, f.Name
			}
		}
	}
}

// Fleet is the fleet on show, "" on every other screen.
func (m *Model) Fleet() string {
	if m.screen == ScreenFleet || m.screen == ScreenStart || m.screen == ScreenStarting || m.screen == ScreenAgents || m.screen == ScreenAgent || m.reads() {
		return m.fleet
	}
	return ""
}

// on is the tab lit: Fleets, the fleet on show, or "", none, on
// This computer and the new-fleet steps.
func (m *Model) on() string {
	switch m.screen {
	case ScreenFleet, ScreenStart, ScreenStarting, ScreenAgents, ScreenAgent, ScreenSettings, ScreenRunLog:
		return m.fleet
	case ScreenMac, ScreenNewFleet, ScreenStop, ScreenCommands:
		return ""
	case ScreenFleets:
	}
	return fleetsTab
}

// tabs is the tab bar's tabs and how many fleets are left out of it. Where they
// don't fit, those that are neither first nor lit go too, the last one first.
func (m *Model) tabs() ([]widgets.Tab, int) {
	tabs, more := m.world.tabs(m.on())
	for i := len(tabs) - 1; i > 1 && widgets.TabsWidth(m.look, tabs, more) > m.width; i-- {
		if !tabs[i].On {
			tabs, more = slices.Delete(tabs, i, i+1), more+1
		}
	}
	return tabs, more
}

// tab moves by steps from the fleet on show, held at either end: Fleets is
// first, then every fleet in the order it lists them, on the tab bar or not.
func (m *Model) tab(by int) {
	at := 0
	for i, f := range m.world.Fleets {
		if f.Name == m.on() {
			at = i + 1
		}
	}
	at = min(max(at+by, 0), len(m.world.Fleets))
	if at == 0 {
		m.back()
		return
	}
	m.openFleet(m.world.Fleets[at-1].Name)
}

// openFleet is name's overview, on its first row: the Engine's
// start while it is down, else its oldest need, else its first action.
func (m *Model) openFleet(name string) {
	m.sawRun()
	m.dropStop()
	m.screen, m.fleet, m.act, m.engine.told, m.openedRuns = ScreenFleet, name, 0, "", false
}

// actOnNeed puts the overview's selection on the need key names, where it
// lists it: a fleet with two opens on the one a person chose.
func (m *Model) actOnNeed(key string) {
	if at := slices.IndexFunc(m.overPicks(), func(p overPick) bool { return p.kind == overNeed && p.key() == key }); at >= 0 {
		m.act, m.placed = at, true
	}
}

// back is Fleets, the selection on the fleet that was on show; from a page of
// This computer it is This computer, on the row that opened it, and from a
// fleet's agents its overview.
func (m *Model) back() {
	if m.screen == ScreenMac && m.macSub != "" {
		subs := m.subs()
		up := len(subs) - 1
		m.macPick, m.macSub, m.macTop = subs[up], strings.Join(subs[:up], pageSep), 0
		return
	}
	if m.screen == ScreenMac && m.macPage != "" {
		m.macSel, m.macPage = m.macPage, ""
		if m.engine.reads != "" && !m.engine.doing {
			m.engine = engineStart{} // said once
		}
		return
	}
	if m.screen == ScreenSettings && m.setting.one != "" {
		m.setting.one = ""
		return
	}
	if m.screen == ScreenAgents || m.reads() {
		m.screen = ScreenFleet
		return
	}
	if m.screen == ScreenAgent {
		m.leaveAgent()
		return
	}
	m.sawRun()
	for i, p := range m.picks() {
		if m.screen == ScreenFleet && p.fleet >= 0 && m.world.Fleets[p.fleet].Name == m.fleet {
			m.sel, m.placed = i, true
		}
	}
	m.dropStop()
	m.screen, m.told, m.engine.told = ScreenFleets, true, ""
}

// scopes is the keys taken now: the help overlay's while it is open, else
// the screen's.
func (m *Model) scopes() []keys.Scope {
	if m.help {
		return []keys.Scope{keys.Help, keys.All}
	}
	return m.screenScopes()
}

// screenScopes is the keys the screen on show takes, which the help overlay
// opened on it lists: every screen's, its own, and the movement keys while it
// has rows.
func (m *Model) screenScopes() []keys.Scope {
	if m.finding || m.screen == ScreenStart {
		return []keys.Scope{keys.Typing}
	}
	if m.screen == ScreenNewFleet {
		return m.newFleetScopes()
	}
	if m.screen == ScreenFleet {
		return m.fleetScopes()
	}
	if m.screen == ScreenAgents {
		return m.treeScopes()
	}
	if m.screen == ScreenAgent {
		return m.agentScopes()
	}
	if m.screen == ScreenStarting {
		out := []keys.Scope{keys.Chosen, keys.All}
		if m.runRows() > 0 {
			out = append(out, keys.Chooses, keys.Rows)
		}
		return out
	}
	if m.screen == ScreenStop {
		return m.stopScopes()
	}
	if m.screen == ScreenMac {
		return m.macScopes()
	}
	if m.screen == ScreenSettings && m.settingVerb() != "" {
		return []keys.Scope{keys.Fleet, keys.Rows, keys.Move, keys.All}
	}
	if m.screen == ScreenCommands || m.reads() {
		return []keys.Scope{keys.Fleet, keys.Rows, keys.All}
	}
	out := []keys.Scope{keys.Fleets, keys.All}
	if len(m.world.Fleets) > 0 { // with none, Fleets is the one tab
		out = append(out, keys.Tabs)
	}
	if m.maker != nil {
		out = append(out, keys.Makes)
	}
	out = append(out, keys.Finds)
	if len(m.picks()) > 0 {
		out = append(out, keys.Move, keys.Rows)
	}
	return out
}

// fleetScopes is the keys a fleet's own screen takes.
func (m *Model) fleetScopes() []keys.Scope {
	out := []keys.Scope{keys.Fleet, keys.Tabs, keys.Finds, keys.All}
	if _, ok := m.opens(); ok || m.canStartEngine() || m.needVerb() != "" || m.rowVerb() != "" {
		out = append(out, keys.Move)
	}
	if m.acts() > 1 {
		out = append(out, keys.Rows)
	}
	return out
}

// Screen is the screen on show.
func (m *Model) Screen() Screen { return m.screen }

// Picked is the agent selected on the Start screen, "" for none or another
// screen.
func (m *Model) Picked() string {
	if m.screen != ScreenStart {
		return ""
	}
	return m.picked()
}

// Size is the terminal's size as the model last heard it: 0 by 0 before then.
func (m *Model) Size() (width, height int) { return m.width, m.height }

// Err is the error line, or "".
func (m *Model) Err() string { return m.err }

// ErrMsg puts an error on the error line, where it stays until the next.
type ErrMsg struct{ Err error }

// ErrNoTerminal is Run's answer off a terminal: a full screen needs one to draw on.
var ErrNoTerminal = errors.New("skein's app draws on a terminal, and this is not one")

// Run runs m full screen on the process's terminal until it quits.
func Run(m *Model) error {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) { //nolint:forbidigo // cli.errors.3: asks whether the stream is a terminal and writes nothing; the program draws through bubbletea
		return ErrNoTerminal
	}
	_, err := tea.NewProgram(program{m}, tea.WithFilter(interruptQuits)).Run()
	return err
}

// interruptQuits has a SIGINT leave as q does, with nil, so no line lands
// under the prompt after the app. Bubbletea's own way out of an interrupt is
// its kill path, which closes the input and restores the terminal without
// waiting for the goroutine still reading it: a data race.
func interruptQuits(_ tea.Model, msg tea.Msg) tea.Msg {
	if _, ok := msg.(tea.InterruptMsg); ok {
		return tea.QuitMsg{}
	}
	return msg
}

// program is m as bubbletea's own model, its view on the alternate screen.
type program struct{ m *Model }

func (p program) Init() tea.Cmd                           { return p.m.Init() }
func (p program) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return p, p.m.Update(msg) }
func (p program) View() tea.View {
	v := tea.NewView(p.m.View())
	v.AltScreen = true
	return v
}
