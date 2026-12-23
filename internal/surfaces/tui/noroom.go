package tui

// Starting the agent picked on the Start screen, on one panel to its end.
// Where a guard holds the start it says which limit is full and at what
// count, and offers a row to pause each idle agent and start the one asked
// for, then one to queue it. The app starts and pauses by the commands a
// person types, each shown before ↵ runs it.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Limit is one counted limit on a start and where it stands: the guard that
// holds it, whose it is (a fleet, a team or a kind), how many run of the most
// that may, and how many of this computer's places other fleets' floors keep.
// Unread is a count that could not be read, never 0 (R5).
type Limit struct {
	Guard, Of       string
	Used, Max, Kept int
	Full, Unread    bool
}

// An Idle is an agent idle at its prompt whose pause makes room for the start,
// and since when, nil where that was not read.
type Idle struct {
	Name  string
	Since *time.Time
}

// A Hold is what a start asked for now would meet. Unread is why that could
// not be read, and then nothing is started (R4). Starts is no guard holding
// it, and Resumes that it goes on with its last conversation. Limits is the
// limits that say where the room is, the full one first; Why is what holds a
// start no counted limit does, in the start's own words. Queues is whether
// asking all the same puts it in the queue, Idle the agents whose pause makes
// room, longest idle first, and IdleWhy why they could not be read.
type Hold struct {
	Agent           string
	Unread          string
	Starts, Resumes bool
	Limits          []Limit
	Why             string
	Queues          bool
	Idle            []Idle
	IdleWhy         string
	At              time.Time
}

// A Did is how a command ended: whether it did what it was asked, whether it
// queued the start instead, whether it ended with no answer yet, and its
// closing line.
type Did struct {
	OK, Queued, Unsure bool
	Says               string
	Agents             []AgentDid // of a fleet's start: what came of each agent
}

// A Hand is what the app acts through. Hold reads what a start would meet and
// changes nothing, and so does Pausable, which reads whether a stop of the
// Engine could pause every agent; Run runs skein with args, as typed. The command wires it
// for a person alone; a test hands in one that records.
type Hand interface {
	Hold(ctx context.Context, fleet, agent string) Hold
	Pausable(ctx context.Context, open int) Pausable
	Run(ctx context.Context, args []string) Did
}

// Acting is m starting and pausing agents through h, under the context
// Reading gave. With none the app shows each command and runs nothing.
func (m *Model) Acting(h Hand) *Model {
	m.hand = h
	return m
}

// starting is one start from ↵ to its end: what it would meet, the row
// selected, what is done now, and what was told of it.
type starting struct {
	fleet, agent string
	asked        int  // counts the readings, so a late one of a start left is dropped
	checking     bool // the reading is out, and nothing was started
	hold         Hold
	sel          int
	doing        string   // "" while nothing runs
	took         elapsed  // how long the start has run
	told         []string // how each step ended
	sent         bool     // the start went through: the roster says when it runs
	retry        bool     // a step failed, so it can be tried again
	refused      bool     // the pause was refused: esc offers the rows again
	paused       string   // the agent paused for a start that then failed
	from         Screen   // the screen esc goes back to: the Start screen, or the agent's own
}

// ended is whether every step of s has ended.
func (s starting) ended() bool { return s.doing == "" && len(s.told) > 0 }

// holdMsg is what the start asked for as the asked-th reading would meet.
type holdMsg struct {
	asked int
	hold  Hold
}

// didMsg is how one step ended, and the step that follows it.
type didMsg struct {
	step step
	did  Did
}

// A step is one command of a start: the pause of agent, or the start.
type step struct {
	pause string // the agent paused, "" for the start
	line  []string
	then  *step
}

// lineOf is the command that does verb to name in the fleet on show: what is
// shown is what is run.
func (m *Model) lineOf(command, name string) []string { return m.lineIn(m.fleet, command, name) }

// lineIn is lineOf for an agent of fleet, on show or not.
func (m *Model) lineIn(fleet, command, name string) []string {
	line := names.Argv(command, name)
	// in the fleet's own folder skein names that fleet already
	if f, ok := m.world.find(fleet); !ok || !f.Here {
		line = append(line, "--fleet", fleet)
	}
	return line
}

// asTyped is lines as a person types them, each run only where the one before
// it did what it was asked.
func asTyped(lines ...[]string) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = names.Tool + " " + strings.Join(l, " ")
	}
	return strings.Join(out, " && ")
}

// canAct is whether ↵ on the Start screen starts the agent picked.
func (m *Model) canAct() bool {
	return m.hand != nil && m.ctx != nil && m.run.doing == "" && m.picked() != ""
}

// ask opens the starting panel on name and reads what its start would meet.
func (m *Model) ask(name string) tea.Cmd {
	from := m.run.from // tried again
	if m.screen != ScreenStarting {
		from = m.screen
	}
	m.dropTold()
	m.run = starting{fleet: m.fleet, agent: name, asked: m.run.asked + 1, checking: true, doing: "Checking for room…", from: from}
	m.screen = ScreenStarting
	hand, parent, fleet, asked := m.hand, m.ctx, m.fleet, m.run.asked
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return holdMsg{asked: asked, hold: hand.Hold(ctx, fleet, name)}
	}
}

// seeHold takes what the start would meet: it starts the agent where nothing
// holds it, and shows what does where something does. A start left meanwhile
// is dropped, and nothing starts.
func (m *Model) seeHold(msg holdMsg) tea.Cmd {
	if msg.asked != m.run.asked || !m.run.checking {
		return nil
	}
	h := msg.hold
	m.run.checking, m.run.doing, m.run.hold = false, "", h
	switch {
	case h.Unread != "":
		m.run.told = []string{h.Agent + " wasn't started: whether it can start couldn't be read: " + h.Unread}
		m.run.retry = true
	case h.Starts:
		return m.do(step{line: m.lineOf(names.Start, h.Agent)})
	case !h.Queues:
		m.run.told = []string{h.Agent + " wasn't started: " + h.Why}
	}
	return nil
}

// do runs s, saying so while it does.
func (m *Model) do(s step) tea.Cmd {
	hand, ctx := m.hand, m.ctx
	run := func() tea.Msg { return didMsg{step: s, did: hand.Run(ctx, s.line)} }
	if s.pause != "" {
		m.run.doing, m.run.took = "Pausing "+s.pause+"…", elapsed{}
		return run
	}
	m.run.doing = "Starting " + m.run.agent + "…"
	if m.run.hold.Resumes {
		m.run.doing = "Resuming " + m.run.agent + "…"
	}
	return tea.Batch(run, m.run.took.count())
}

// did takes how a step ended: a pause that did not is where the start ends,
// neither made nor queued, and one that did goes on to the start. The fleet
// is read again at the end.
func (m *Model) did(msg didMsg) tea.Cmd {
	r, d := &m.run, msg.did
	r.doing = ""
	switch {
	case msg.step.pause != "" && !d.OK:
		how := msg.step.pause + " wasn't paused: "
		if d.Unsure {
			how = "skein can't tell yet whether " + msg.step.pause + " is paused: "
		}
		r.told = append(r.told, how+d.Says, r.agent+" wasn't started, and it isn't queued.")
		r.refused, r.retry = true, true
	case msg.step.pause != "":
		r.told = append(r.told, msg.step.pause+" is paused. Its files and conversation are kept.")
		r.paused = msg.step.pause
		return m.do(*msg.step.then)
	case d.OK:
		r.sent = true
		r.told = append(r.told, "") // startedWords says it, from the roster
	case d.Queued:
		r.told = append(r.told, d.Says)
	case d.Unsure:
		r.told = append(r.told, "skein can't tell yet whether "+r.agent+" started: "+d.Says)
		r.retry = true
	default:
		r.told = append(r.told, r.agent+" didn't start: "+d.Says)
		r.retry = true
	}
	return tea.Batch(m.read(true), m.readRoster())
}

// runRows is how many rows of the starting panel select.
func (m *Model) runRows() int {
	r := m.run
	switch {
	case r.doing != "":
		return 0
	case r.ended() && r.retry && r.paused != "":
		return 2
	case r.ended() && r.retry:
		return 1
	case r.ended():
		return 0
	}
	return len(r.hold.Idle) + 1 // Queue, the last
}

// steps is what ↵ does on the offer's selected row, the pause then the start,
// or the start alone, which queues it.
func (m *Model) steps() []step {
	r := m.run
	if r.doing != "" || r.ended() || r.hold.Agent == "" {
		return nil
	}
	start := step{line: m.lineOf(names.Start, r.agent)}
	if r.sel < len(r.hold.Idle) {
		idle := r.hold.Idle[r.sel].Name
		return []step{{pause: idle, line: m.lineOf(names.Park, idle), then: &start}, start}
	}
	return []step{start}
}

// runLines is the commands ↵ runs on the starting panel, none where it runs
// none.
func (m *Model) runLines() [][]string {
	var out [][]string
	for _, s := range m.steps() {
		out = append(out, s.line)
	}
	return out
}

// choose is ↵ on the starting panel.
func (m *Model) choose() tea.Cmd {
	if m.runRows() == 0 {
		return nil
	}
	if m.run.ended() {
		if m.run.sel == 1 {
			return m.ask(m.run.paused)
		}
		return m.ask(m.run.agent)
	}
	return m.do(m.steps()[0])
}

// leaveRun is esc on the starting panel: the Start screen, its agents read
// again, or the rows again after a refused pause. A reading out is dropped,
// so nothing starts after it; a command that runs goes on, and the Start
// screen says how it ends.
func (m *Model) leaveRun() tea.Cmd {
	from := m.run.from
	if m.run.checking {
		m.run = starting{asked: m.run.asked}
	}
	if m.run.ended() && m.run.refused {
		return m.ask(m.run.agent)
	}
	if from == ScreenAgent {
		m.screen = ScreenAgent
		return tea.Batch(m.readRoster(), m.readAgent())
	}
	m.screen = ScreenStart
	return m.readRoster()
}

// ranAnyway takes back that an agent wasn't started, or is queued, once it is
// read as running.
func (m *Model) ranAnyway() {
	r := &m.run
	if !r.ended() || r.sent || !m.world.runs(r.fleet, r.agent) {
		return
	}
	told := []string{""} // startedWords says it
	if r.paused != "" {
		told = []string{r.told[0], ""}
	}
	r.told, r.sent, r.retry, r.refused, r.sel, r.paused, r.hold.Starts = told, true, false, false, 0, "", false
}

// runs is whether agent of fleet was read as running.
func (w World) runs(fleet, agent string) bool {
	f, _ := w.find(fleet)
	return slices.ContainsFunc(f.Runs, func(a AtWork) bool { return a.Agent == agent })
}

// runKeys is the starting panel's keys: ↵ and the arrows only where a row
// selects.
func (m *Model) runKeys() []widgets.Key {
	var out []widgets.Key
	if m.runRows() > 0 {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true}, widgets.Key{Cap: "↵", Words: m.chooseWord()})
	}
	return append(out, widgets.Key{Cap: capEsc, Words: wordBack})
}

// chooseWord is what ↵ does on the starting panel's selected row.
func (m *Model) chooseWord() string {
	switch {
	case m.run.ended():
		return "try again"
	case m.run.sel < len(m.run.hold.Idle):
		return "pause and start"
	}
	return "queue"
}

// startedWords is what is known of an agent whose start went through: that it
// runs only once its session was read, and who starts after it.
func (m *Model) startedWords() []string {
	r := m.run
	word := " is starting."
	if m.world.runs(r.fleet, r.agent) {
		word = " is running."
	}
	for _, a := range m.roster.Members {
		if m.roster.Fleet == r.fleet && a.Name == r.agent && a.Status == StatusRunning {
			word = " is running."
		}
	}
	how := " It began a new conversation."
	if r.hold.Resumes {
		how = " It went on with its last conversation."
	}
	if !r.hold.Starts {
		how = "" // the reading before the pause doesn't say
	}
	out := []string{r.agent + word + how}
	if ns := m.roster.waitingOn(r.agent); m.roster.Fleet == r.fleet && len(ns) > 0 {
		verb := " more start"
		if len(ns) == 1 {
			verb += "s"
		}
		out = append(out, strconv.Itoa(len(ns))+verb+" once it is ready: "+strings.Join(ns, ", ")+".")
	}
	return out
}

// toldWords is each step of the start that ended, then what is done now.
func (m *Model) toldWords() []string {
	var out []string
	for _, t := range m.run.told {
		if t == "" {
			out = append(out, m.startedWords()...)
			continue
		}
		out = append(out, t)
	}
	if m.run.doing != "" {
		out = append(out, m.run.doing+m.run.took.words())
	}
	return out
}

// lastRows is how the last start went, for the Start screen it was made from.
func (m *Model) lastRows() []widgets.PanelRow {
	words := m.toldWords()
	if len(words) == 0 || m.run.fleet != m.fleet {
		return nil
	}
	return append(m.wrap(strings.Join(words, " "), false), widgets.PanelRow{})
}

// leftRows is how a start left before its end goes, for Fleets and an overview:
// by its fleet's name where that is not the one on show.
func (m *Model) leftRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	if says := m.leftDeed(); says != "" {
		rows = m.wrap(says, false)
	}
	words := m.toldWords()
	if len(words) == 0 {
		return rows
	}
	of := ""
	if m.screen != ScreenFleet || m.run.fleet != m.fleet {
		of = m.run.fleet + ": "
	}
	return append(rows, m.wrap(of+strings.Join(words, " "), false)...)
}

// sawRun forgets a start that ended, once the person leaves a screen that said
// how: one still under way, or that ended behind another screen, is kept.
func (m *Model) sawRun() {
	switch m.screen {
	case ScreenFleets, ScreenFleet, ScreenStart:
		if m.run.ended() {
			m.run = starting{asked: m.run.asked}
		}
		if m.screen != ScreenStart {
			m.sawDeed()
		}
	case ScreenStarting, ScreenMac, ScreenNewFleet, ScreenStop, ScreenAgents, ScreenAgent,
		ScreenCommands, ScreenSettings, ScreenRunLog: // none says how
	}
}

// runsRow is the exact commands ↵ runs, whole, whatever the key bar has room
// for.
func (m *Model) runsRow(lines ...[]string) []widgets.PanelRow {
	if len(lines) == 0 {
		return nil
	}
	return append([]widgets.PanelRow{{}}, m.typedRows(lines...)...)
}

// words is l as the full limit, whose fleet is on show.
func (l Limit) words() string {
	most := " runs at most " + strconv.Itoa(l.Max)
	are := " at once, and " + strconv.Itoa(l.Used) + " are running."
	if l.Used == 1 {
		are = " at once, and 1 is running."
	}
	switch {
	case l.Guard == spec.GuardShare:
		return "Team " + l.Of + most + " " + plural(l.Max, "agent") + are
	case l.Guard == spec.GuardKind:
		return "The fleet" + most + " of kind " + l.Of + are
	case l.Guard == spec.GuardMachine && l.Used < l.Max:
		return "This computer keeps " + strconv.Itoa(l.Kept) + " of its " + strconv.Itoa(l.Max) + " places for other fleets, and the other " + strconv.Itoa(l.Max-l.Kept) + " are taken."
	case l.Guard == spec.GuardMachine:
		return "This computer" + most + " " + plural(l.Max, "agent") + are
	}
	return l.Of + most + " " + plural(l.Max, "agent") + are
}

// room is l as a limit that isn't full, or its count as unread.
func (l Limit) room() string {
	who := l.Of
	if l.Guard == spec.GuardMachine {
		who = "This computer"
	}
	if l.Unread {
		return who + "'s count is unread."
	}
	return who + " has room: " + strconv.Itoa(l.Used) + " of " + strconv.Itoa(l.Max) + " running."
}

// plural is word for n of it.
func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// runEdge is the starting panel's words on its top edge: the full limit's
// count, or the fleet's room.
func (m *Model) runEdge() string {
	r := m.run
	if l := r.hold.Limits; r.doing == "" && !r.ended() && len(l) > 0 && l[0].Full {
		return "no room: " + strconv.Itoa(l[0].Used) + " of " + strconv.Itoa(l[0].Max) + " running"
	}
	if m.roster.Fleet != r.fleet || !m.roster.Read {
		return ""
	}
	return m.roster.room()
}

// nobody is why no pause is offered, where a pause would make room.
func (h Hold) nobody(fleet string) string {
	if h.IdleWhy != "" {
		return "Who is idle couldn't be read, so nobody can be paused: " + h.IdleWhy
	}
	who := "Nobody in " + fleet
	switch l := h.Limits[0]; l.Guard {
	case spec.GuardShare:
		who = "Nobody in team " + l.Of
	case spec.GuardKind:
		who = "No " + l.Of + " in " + fleet
	}
	return who + " is idle, so nobody can be paused."
}

// wordPause says what a pause is, where one is first offered.
const wordPause = "Pausing closes an agent's session. Its files and conversation are kept, and its next start goes on from there."

// wordWait says what a queued start may do by itself: its round pauses an
// agent idle past its park_after to make room.
const wordWait = "While it waits, skein itself may pause an agent that has been idle long enough."

// runPanel is the starting panel in n lines: the steps and how they ended,
// or what holds the start and the rows that get round it.
func (m *Model) runPanel(n int) []widgets.PanelRow {
	if words := m.toldWords(); len(words) > 0 {
		return window(m.toldRows(words), n)
	}
	return m.offerRows(n)
}

// toldRows is words, a paragraph each, then the rows that try again.
func (m *Model) toldRows(words []string) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for _, w := range words {
		rows = append(rows, m.wrap(w, false)...)
	}
	for i := range m.runRows() {
		if i == 0 {
			rows = append(rows, widgets.PanelRow{})
		}
		text := "Try again"
		if i == 1 {
			text = "Start " + m.run.paused + " again"
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: i == m.run.sel})
	}
	return rows
}

// offerRows is what holds the start and the rows that get round it, in n
// lines. The commands ↵ runs are its last lines and always show; idle agents
// that do not fit are counted.
func (m *Model) offerRows(n int) []widgets.PanelRow {
	r, h := m.run, m.run.hold
	queue := "Queue " + r.agent
	width := ansi.StringWidth(queue)
	for _, a := range h.Idle {
		width = max(width, ansi.StringWidth("Pause "+a.Name+" and start "+r.agent))
	}
	top, says := m.heldRows(), "starts by itself once it can"
	var idle, end []widgets.PanelRow
	if len(h.Limits) > 0 {
		says = "starts when there is room"
	}
	for i, a := range h.Idle {
		text := padTo("Pause "+a.Name+" and start "+r.agent, width)
		if a.Since != nil {
			text += "   idle " + age(h.At.Sub(*a.Since))
		}
		idle = append(idle, widgets.PanelRow{Text: text, Sel: i == r.sel})
	}
	if len(idle) > 0 {
		end = m.wrap(wordPause, true)
	}
	end = append(end, widgets.PanelRow{}, widgets.PanelRow{Text: "Or wait", Head: true},
		widgets.PanelRow{Text: padTo(queue, width) + "   " + says, Sel: r.sel == len(h.Idle)})
	if len(idle) > 0 {
		end = append(end, m.wrap(wordWait, true)...)
	}
	runs := m.runsRow(m.runLines()...)
	return slices.Concat(top, idleIn(idle, n-len(top)-len(end)-len(runs)), end, runs)
}

// heldRows is what holds the start: each limit in words and, where a pause
// would make room, the head its rows go under, or why there are none. What no
// counted limit holds is said in the start's own words.
func (m *Model) heldRows() []widgets.PanelRow {
	h := m.run.hold
	if len(h.Limits) == 0 {
		return m.wrap(m.run.agent+" can't start now: "+h.Why, false)
	}
	var rows []widgets.PanelRow
	for _, l := range h.Limits {
		text := l.room()
		if l.Full {
			text = l.words()
		}
		rows = append(rows, m.wrap(text, false)...)
	}
	rows = append(rows, widgets.PanelRow{}, widgets.PanelRow{Text: "Make room", Head: true})
	if len(h.Idle) == 0 {
		rows = append(rows, m.wrap(h.nobody(m.run.fleet), true)...)
	}
	return rows
}

// idleIn is the idle agents' rows in n lines, those left out counted, the
// selected one kept in sight.
func idleIn(rows []widgets.PanelRow, n int) []widgets.PanelRow {
	n = max(n, 2)
	if len(rows) <= n {
		return rows
	}
	kept := window(rows, n-1)
	return append(slices.Clone(kept), widgets.PanelRow{Text: "↓ " + strconv.Itoa(len(rows)-len(kept)) + " more idle", Dim: true})
}
