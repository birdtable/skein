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
	Agents             []AgentDid // of a start or a fleet's stop: what came of each agent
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
	doing        string      // "" while nothing runs
	took         elapsed     // how long the start has run
	told         []toldStep  // how each step ended
	went         AgentResult // of a start that went through: with a new conversation or its last, Waits where that was not said
	in           string      // where its session is, "" until that is read
	sent         bool        // the start went through: the roster says when it runs
	retry        bool        // a step failed, so it can be tried again
	refused      bool        // the pause was refused: esc offers the rows again
	paused       string      // the agent paused for a start that then failed
	from         Screen      // the screen esc goes back to: the Start screen, or the agent's own
}

// A toldStep is how one step of a start ended, after its mark. One that says
// nothing is the start that went through, which startedSteps says as it is read.
type toldStep struct{ mark, says string }

// markFailed is the mark of a step that did not do what it was asked.
const markFailed = "✗"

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
		m.run.told = []toldStep{{markFailed, h.Agent + " wasn't started: whether it can start couldn't be read: " + h.Unread}}
		m.run.retry = true
	case h.Starts:
		return m.do(step{line: m.lineOf(names.Start, h.Agent)})
	case !h.Queues:
		m.run.told = []toldStep{{markFailed, h.Agent + " wasn't started: " + h.Why}}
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
	m.run.doing = "Starting " + m.run.agent + m.run.with() + "…"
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
		r.told = append(r.told, toldStep{markFailed, how + d.Says}, toldStep{markFailed, r.agent + " wasn't started, and it isn't queued."})
		r.refused, r.retry = true, true
	case msg.step.pause != "":
		r.told = append(r.told, toldStep{markDone, "Paused " + msg.step.pause + ". Its work and conversation are kept."})
		r.paused = msg.step.pause
		return m.do(*msg.step.then)
	case d.OK:
		r.sent = true
		r.told = append(r.told, toldStep{}) // startedSteps says it, from the roster
		if at := slices.IndexFunc(d.Agents, func(a AgentDid) bool { return a.Agent == r.agent }); at >= 0 {
			r.went = d.Agents[at].Result
		}
	case d.Queued:
		r.told = append(r.told, toldStep{markLater, d.Says})
	case d.Unsure:
		r.told = append(r.told, toldStep{markLater, "skein can't tell yet whether " + r.agent + " started: " + d.Says})
		r.retry = true
	default:
		r.told = append(r.told, toldStep{markFailed, r.agent + " didn't start: " + d.Says})
		r.retry = true
	}
	return tea.Batch(m.read(true), m.readRoster(), m.readPlace())
}

// A runPick is one row of the starting panel that selects: what it does, its
// words, what is said beside them, and the key bar's word for ↵.
type runPick struct {
	kind             runKind
	text, says, verb string
}

// A runKind is what such a row does.
type runKind int

const (
	runPause  runKind = iota // pause an idle agent, then start the one asked for
	runQueue                 // the start alone, which waits
	runAgain                 // the start again, after one that failed
	runPaused                // a start of the agent paused for it
	runTalk                  // into the session of the agent started
	runTeam                  // its team in the tree
	runStop                  // stand it down again
)

// picksNow is the rows of the starting panel that select, none while a step
// runs.
func (m *Model) picksNow() []runPick {
	r := m.run
	switch {
	case r.doing != "" || r.hold.Agent == "" && !r.ended():
		return nil
	case r.ended() && r.retry && r.paused != "":
		return []runPick{{runAgain, "Try again", "", "try again"}, {runPaused, "Start " + r.paused + " again", "", wordStart}}
	case r.ended() && r.retry:
		return []runPick{{runAgain, "Try again", "", "try again"}}
	case r.sent:
		return m.sentPicks()
	case r.ended():
		return nil
	}
	var out []runPick
	for _, a := range r.hold.Idle {
		p := runPick{kind: runPause, text: "Pause " + a.Name + " and start " + r.agent, verb: "pause and start"}
		if a.Since != nil {
			p.says = a.Name + " is idle " + age(r.hold.At.Sub(*a.Since))
		}
		out = append(out, p)
	}
	return append(out, runPick{runQueue, "Queue it", m.queueSays(), "queue"})
}

// queueSays is when a start that is queued now is made: by itself only where
// skein starts the fleet's queue.
func (m *Model) queueSays() string {
	f, _ := m.world.find(m.run.fleet)
	switch {
	case f.Keeps == KeepsNot:
		return "waits: skein doesn't start " + m.run.fleet + "'s queue"
	case f.Keeps == KeepsStopped:
		return "waits: skein stopped starting " + m.run.fleet + "'s queue"
	case len(m.run.hold.Limits) == 0:
		return "starts by itself once it can"
	}
	return "starts by itself when room frees"
}

// sentPicks is what a person can do with an agent whose start went through.
func (m *Model) sentPicks() []runPick {
	r := m.run
	var out []runPick
	if _, can := m.hand.(Enterer); can {
		out = append(out, runPick{runTalk, "Talk to " + r.agent, r.in, VerbTalk})
	}
	if says := m.teamSays(); says != "" {
		out = append(out, runPick{runTeam, "Its team …", says, wordOpen})
	}
	if m.hasScreen(Need{Fleet: r.fleet, Agent: r.agent}) {
		out = append(out, runPick{runStop, "Stop", "", names.Last(names.Stop)})
	}
	return out
}

// teamSays counts the agent started and everyone below it by where each
// stands, "" where it leads nobody or the roster was not read.
func (m *Model) teamSays() string {
	if m.roster.Fleet != m.run.fleet || !m.roster.Read {
		return ""
	}
	in := map[string]bool{m.run.agent: true}
	for grew := true; grew; {
		grew = false
		for _, a := range m.roster.Members {
			if in[a.Lead] && !in[a.Name] {
				in[a.Name], grew = true, true
			}
		}
	}
	if len(in) == 1 {
		return ""
	}
	waiting := m.roster.waitingOn(m.run.agent)
	counts, order := map[string]int{}, []string{wordStarting, wordRunning, "waiting", wordDown, wordQueued, "on demand", "held by you", wordOff, wordUnread}
	for _, a := range m.roster.Members {
		word := candidate{Member: a}.state()
		switch {
		case !in[a.Name]:
			continue
		case a.Name == m.run.agent && !m.isUp() || a.Status == StatusRunning && m.world.starts(m.run.fleet, a.Name):
			word = wordStarting
		case a.Name == m.run.agent || a.Status == StatusRunning:
			word = wordRunning
		case slices.Contains(waiting, a.Name):
			word = "waiting"
		}
		counts[word]++
	}
	var parts []string
	for _, w := range order {
		if counts[w] > 0 {
			parts = append(parts, strconv.Itoa(counts[w])+" "+w)
		}
	}
	return strconv.Itoa(len(in)) + ": " + strings.Join(parts, ", ")
}

// runRows is how many rows of the starting panel select.
func (m *Model) runRows() int { return len(m.picksNow()) }

// runPicked is the row selected, false for none.
func (m *Model) runPicked() (runPick, bool) {
	ps := m.picksNow()
	if len(ps) == 0 {
		return runPick{}, false
	}
	return ps[min(m.run.sel, len(ps)-1)], true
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

// runTyped is the command the key bar shows on the starting panel: the first
// that ↵ runs on a row that makes room, and the start's own on any other.
func (m *Model) runTyped() string {
	if steps := m.steps(); len(steps) > 0 {
		return asTyped(steps[0].line)
	}
	if p, _ := m.runPicked(); p.kind == runPaused {
		return asTyped(m.lineOf(names.Start, m.run.paused))
	}
	return asTyped(m.lineOf(names.Start, m.run.agent))
}

// choose is ↵ on the starting panel.
func (m *Model) choose() tea.Cmd {
	p, ok := m.runPicked()
	if !ok {
		return nil
	}
	switch p.kind {
	case runAgain:
		return m.ask(m.run.agent)
	case runPaused:
		return m.ask(m.run.paused)
	case runTalk:
		in, can := m.hand.(Enterer)
		if !can {
			return nil
		}
		m.err = ""
		return tea.Exec(in.Enter(m.ctx, m.run.fleet, m.run.agent), func(err error) tea.Msg { return enteredMsg{err: err} })
	case runTeam:
		agent := m.run.agent
		m.screen = ScreenFleet
		m.sawRun()
		cmd := m.openAgents(m.fleet)
		m.agents.sel = agent
		return cmd
	case runStop:
		// its own screen says how a stop goes, over the start it ends
		agent := m.run.agent
		m.screen = ScreenFleet
		return tea.Batch(m.openAgentIn(m.run.fleet, agent), m.doTo(actStop, "Stopping "+agent+"…", m.lineOf(names.Stop, agent)))
	case runPause, runQueue:
	}
	return m.do(m.steps()[0])
}

// readPlace reads where the session of the agent started is, for the row that
// talks to it.
func (m *Model) readPlace() tea.Cmd {
	src, ctx, fleet, name := m.agentSrc, m.ctx, m.run.fleet, m.run.agent
	if _, can := m.hand.(Enterer); !can || src == nil || ctx == nil || !m.run.sent || m.run.in != "" {
		return nil
	}
	return func() tea.Msg { return talkMsg{read: src.Agent(ctx, fleet, name)} }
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
	told := []toldStep{{}} // startedSteps says it
	if r.paused != "" {
		told = []toldStep{r.told[0], {}}
	}
	r.told, r.sent, r.retry, r.refused, r.sel, r.paused, r.hold.Starts = told, true, false, false, 0, "", false
}

// runs is whether agent of fleet was read as running.
func (w World) runs(fleet, agent string) bool {
	f, _ := w.find(fleet)
	return slices.ContainsFunc(f.Runs, func(a AtWork) bool { return a.Agent == agent })
}

// starts is whether agent of fleet runs and is not at its prompt yet.
func (w World) starts(fleet, agent string) bool {
	f, _ := w.find(fleet)
	return slices.ContainsFunc(f.Runs, func(a AtWork) bool { return a.Agent == agent && a.State == wordStarting })
}

// runKeys is the starting panel's keys: ↵ and the arrows only where a row
// selects.
func (m *Model) runKeys() []widgets.Key {
	out := []widgets.Key{{Cap: capEsc, Words: wordBack}}
	if p, ok := m.runPicked(); ok {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true}, widgets.Key{Cap: "↵", Words: p.verb})
	}
	return out
}

// isUp is whether the agent started was read as running, past its start.
func (m *Model) isUp() bool {
	r := m.run
	if m.world.starts(r.fleet, r.agent) {
		return false
	}
	return m.world.runs(r.fleet, r.agent) || m.roster.Fleet == r.fleet &&
		slices.ContainsFunc(m.roster.Members, func(a Member) bool { return a.Name == r.agent && a.Status == StatusRunning })
}

// with is the conversation the start goes on with, as its own answer said it,
// else as its dry run did, "" where neither could: one read before a pause made
// room says only what held it.
func (s starting) with() string {
	switch {
	case s.went == AgentResumed || s.went == AgentWaits && s.hold.Starts && s.hold.Resumes:
		return ", with its last conversation"
	case s.went == AgentStarted || s.went == AgentWaits && s.hold.Starts:
		return ", with a new conversation"
	}
	return ""
}

// startedStep is what is known of an agent whose start went through: that it is
// up only once its session was read, and who starts after it.
func (m *Model) startedStep() toldStep {
	r := m.run
	out := toldStep{markDoing, "Starting " + r.agent + r.with() + "."}
	if m.isUp() {
		out = toldStep{markDone, "Started " + r.agent + r.with() + "."}
	}
	if ns := m.roster.waitingOn(r.agent); m.roster.Fleet == r.fleet && len(ns) > 0 {
		verb := " start"
		if len(ns) == 1 {
			verb = " starts"
		}
		out.says += " " + some(ns) + verb + " once it's at its prompt."
	}
	return out
}

// toldSteps is each step of the start that ended, then what is done now.
func (m *Model) toldSteps() []toldStep {
	var out []toldStep
	for _, t := range m.run.told {
		if t.says == "" {
			t = m.startedStep()
		}
		out = append(out, t)
	}
	if m.run.doing != "" {
		out = append(out, toldStep{markDoing, m.run.doing + m.run.took.words()})
	}
	return out
}

// toldWords is toldSteps in words alone, for a screen that is not the start's.
func (m *Model) toldWords() []string {
	var out []string
	for _, t := range m.toldSteps() {
		out = append(out, t.says)
	}
	return out
}

// lastRows is how the last start went, for the Start screen it was made from.
func (m *Model) lastRows() []widgets.PanelRow {
	words := m.toldWords()
	if len(words) == 0 || m.run.fleet != m.fleet {
		return nil
	}
	return append([]widgets.PanelRow{{}}, m.wrap(strings.Join(words, " "), false)...)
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
	return l.Of + "'s share of this computer is " + strconv.Itoa(l.Max) + " " + plural(l.Max, "agent") + ", and " + strconv.Itoa(l.Used) + " " + isAre(l.Used) + " running."
}

// isAre is the verb for n.
func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// room is l as a limit that isn't full, beside one that is, or its count as
// unread.
func (l Limit) room() string {
	who := l.Of
	if l.Guard == spec.GuardMachine {
		who = "This computer"
	}
	if l.Unread {
		return who + "'s count is unread."
	}
	return who + " runs " + strconv.Itoa(l.Max) + " at most."
}

// plural is word for n of it.
func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// runEdge is where the start stands, on the panel's top edge.
func (m *Model) runEdge() string {
	r := m.run
	switch {
	case r.checking:
		return wordReading
	case r.sent && m.isUp():
		return wordRunning
	case r.doing != "" || r.sent:
		return wordStarting
	case r.ended() && r.told[len(r.told)-1].mark == markLater && !r.retry:
		return wordQueued
	case r.ended():
		return "not started"
	case len(r.hold.Limits) > 0:
		return "no room"
	}
	return "can't start yet"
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
const wordPause = "Pausing closes an agent; its work and conversation are kept."

// runPanel is the starting panel in n lines: the steps and how they ended, or
// what holds the start, then the rows that follow from it.
func (m *Model) runPanel(n int) []widgets.PanelRow {
	top := []widgets.PanelRow{{}}
	steps := m.toldSteps()
	for _, t := range steps {
		top = append(top, m.marked(t.mark, t.says)...)
	}
	if len(steps) == 0 {
		top = append(top, m.heldRows()...)
	}
	picks := m.pickRows()
	if len(picks) == 0 {
		return window(top, n)
	}
	top = append(top, widgets.PanelRow{})
	return append(top, idleIn(picks, n-len(top))...)
}

// pickRows is the rows that select, what is said beside each in a column.
func (m *Model) pickRows() []widgets.PanelRow {
	ps := m.picksNow()
	width := 0
	for _, p := range ps {
		width = max(width, ansi.StringWidth(p.text))
	}
	var rows []widgets.PanelRow
	for i, p := range ps {
		text := p.text
		if p.says != "" {
			text = padTo(text, max(width, pickAt)) + "    " + p.says
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: i == min(m.run.sel, len(ps)-1)})
	}
	return rows
}

// pickAt is the least room such a row's words take before what is said of it.
const pickAt = 24

// heldRows is what holds the start: the full limit in words with the other
// beside it, then what a pause is, or why none would make room. What no counted
// limit holds is said in the start's own words.
func (m *Model) heldRows() []widgets.PanelRow {
	h := m.run.hold
	if len(h.Limits) == 0 {
		return m.says(m.run.agent+" can't start yet: "+h.Why, false)
	}
	text := m.run.agent + " can't start yet."
	for _, l := range h.Limits {
		if l.Full {
			text += " " + l.words()
		} else {
			text += " (" + l.room() + ")"
		}
	}
	about := wordPause
	if len(h.Idle) == 0 {
		about = h.nobody(m.run.fleet)
	}
	return slices.Concat(m.says(text, false), []widgets.PanelRow{{}}, m.says(about, false))
}

// idleIn is the rows that select in n lines, those left out counted and the
// selected one kept in sight.
func idleIn(rows []widgets.PanelRow, n int) []widgets.PanelRow {
	n = max(n, 2)
	if len(rows) <= n {
		return rows
	}
	kept := window(rows, n-1)
	return append(slices.Clone(kept), widgets.PanelRow{Text: "↓ " + strconv.Itoa(len(rows)-len(kept)) + " more", Dim: true})
}
