package tui

// A fleet's stop: the row that says what it would do, each agent as it stands
// down, and how it ended, with what to do about one that stayed up.

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// What the screens say of an agent's work, in one place.
const (
	workSaved    = "clean, pushed"
	workClean    = "clean" // it has nowhere to push to
	workUnknown  = "stood down"
	allSaved     = "Everything was clean and pushed."
	downSaved    = " stood down, clean and pushed."
	keepsRunning = "It keeps running, so nothing is lost."
)

// A Work is what of a running agent's work is not saved: files changed and
// commits not pushed, nil where that was not read, or it has nowhere to push to.
type Work struct {
	Agent           string
	Dirty, Unpushed *int
}

// saved is whether w was read with nothing unsaved.
func (w Work) saved() bool { return w.Dirty != nil && !w.unsaved() }

// unsaved is whether w was read with something unsaved.
func (w Work) unsaved() bool {
	return w.Dirty != nil && *w.Dirty > 0 || w.Unpushed != nil && *w.Unpushed > 0
}

// says is how w reads once its agent stood down.
func (w Work) says() string {
	switch {
	case !w.saved():
		return workUnknown
	case w.Unpushed == nil:
		return workClean
	}
	return workSaved
}

// A WorkSource reads the work of fleet's running agents. The command wires it;
// a test hands one in.
type WorkSource func(ctx context.Context, fleet string) []Work

// Saving is m reading what a fleet's stop would find, through src, under the
// context Reading gave. With none, the Stop row says only how many stand down.
func (m *Model) Saving(src WorkSource) *Model {
	m.workSrc = src
	return m
}

// workRead is the work of fleet's agents as read at key, which says who ran
// then and in what state, so that it is read again only once that changed.
type workRead struct {
	fleet, key string
	of         map[string]Work
}

type workMsg struct {
	fleet, key string
	work       []Work
}

// readWork is the command that reads the work of the agents that run in the fleet on
// show, nil where nothing changed since it was last read.
func (m *Model) readWork() tea.Cmd {
	f, ok := m.world.find(m.fleet)
	if m.screen != ScreenFleet || !ok || !f.Read || f.Running == 0 || m.workSrc == nil || m.ctx == nil {
		return nil
	}
	var states strings.Builder
	for _, r := range f.Runs {
		states.WriteString(r.Agent + ":" + r.State + " ")
	}
	key := states.String()
	if m.work.fleet == f.Name && m.work.key == key {
		return nil
	}
	if m.work.fleet != f.Name {
		m.work = workRead{fleet: f.Name}
	}
	m.work.key = key
	src, parent := m.workSrc, m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return workMsg{fleet: f.Name, key: key, work: src(ctx, f.Name)}
	}
}

// seeWork takes msg where its fleet is still the one read. What was read of an
// agent that runs no more is kept.
func (m *Model) seeWork(msg workMsg) {
	if msg.fleet != m.work.fleet {
		return
	}
	of := map[string]Work{}
	maps.Copy(of, m.work.of)
	for _, w := range msg.work {
		of[w.Agent] = w
	}
	m.work.of = of
}

// stopSays is what a stop of f would do, as far as its agents' work was read:
// one not read is never said to have none unsaved (R5).
func (m *Model) stopSays(f Fleet) string {
	unsaved, unread := 0, max(f.Running-len(f.Runs), 0)
	for _, r := range f.Runs {
		switch w, ok := m.work.of[r.Agent]; {
		case !ok || m.work.fleet != f.Name || w.Dirty == nil:
			unread++
		case w.unsaved():
			unsaved++
		}
	}
	says := "stands " + strconv.Itoa(f.Running-unsaved) + " down"
	switch {
	case unsaved == 1:
		return says + "; 1 has unsaved work and stays up"
	case unsaved > 1:
		return says + "; " + strconv.Itoa(unsaved) + " have unsaved work and stay up"
	case unread > 0 && (m.workSrc == nil || len(m.work.of) == 0): // not yet read
		return says
	case unread > 0:
		return says + "; the work of " + strconv.Itoa(unread) + " was not read"
	}
	return says + "; none has unsaved work"
}

// A fleetStop is one stop of fleet from ↵ to its end: who ran as it began, and,
// once it ended, when, what came of each agent and what it said.
type fleetStop struct {
	fleet  string
	doing  bool
	ran    []string
	at     time.Time
	agents []AgentDid
	told   string // of one that failed, or whose end is not known
	in     string // the program that holds the session of the first that stayed up
}

// fleetStopMsg is how the stop of fleet ended.
type fleetStopMsg struct {
	fleet string
	did   Did
	at    time.Time
}

// canStop is whether ↵ on a Stop row stops its fleet.
func (m *Model) canStop() bool { return m.hand != nil && m.ctx != nil && !m.standsDown.doing }

// stopFleet stops the fleet on show: choosing the row is the yes.
func (m *Model) stopFleet() tea.Cmd {
	f, ok := m.world.find(m.fleet)
	if !ok || !m.canStop() {
		return nil
	}
	m.dropTold()
	m.standsDown = fleetStop{fleet: f.Name, doing: true}
	for _, r := range f.Runs {
		m.standsDown.ran = append(m.standsDown.ran, r.Agent)
	}
	line := names.Argv(names.Down)
	if !f.Here { // in the fleet's own folder skein names that fleet already
		line = append(line, "--fleet", f.Name)
	}
	hand, ctx := m.hand, m.ctx
	return func() tea.Msg {
		did := hand.Run(ctx, line)
		return fleetStopMsg{fleet: f.Name, did: did, at: time.Now()}
	}
}

// stoppedFleet takes how the stop ended, and reads the fleets again.
func (m *Model) stoppedFleet(msg fleetStopMsg) tea.Cmd {
	s := &m.standsDown
	if s.fleet != msg.fleet {
		return m.read(true)
	}
	s.doing, s.at, s.agents = false, msg.at, msg.did.Agents
	switch {
	case msg.did.Unsure:
		s.told = "skein can't tell yet whether " + msg.fleet + " stopped: " + msg.did.Says
	case !msg.did.OK && len(s.kept()) == 0:
		s.told = msg.fleet + " didn't stop: " + msg.did.Says
	}
	m.act = 0
	if kept := s.kept(); len(kept) > 0 && m.agentSrc != nil && m.ctx != nil {
		src, ctx := m.agentSrc, m.ctx
		return tea.Batch(m.read(true), func() tea.Msg { return talkMsg{read: src.Agent(ctx, msg.fleet, kept[0].Agent)} })
	}
	return m.read(true)
}

// kept is the agents that s left running.
func (s *fleetStop) kept() []AgentDid {
	return slices.DeleteFunc(slices.Clone(s.agents), func(a AgentDid) bool { return a.Result != AgentKept })
}

// stopOn is the stop said on f's overview, nil for none.
func (m *Model) stopOn(f Fleet) *fleetStop {
	if s := &m.standsDown; s.fleet == f.Name {
		return s
	}
	return nil
}

// stops is whether the overview on show is of a fleet that is stopping.
func (m *Model) stops() bool {
	return m.screen == ScreenFleet && m.standsDown.doing && m.standsDown.fleet == m.fleet
}

// stopKept is the agents the last stop of f left running that still run, whose
// choices are all that the overview shows.
func (m *Model) stopKept(f Fleet) []AgentDid {
	s := m.stopOn(f)
	if s == nil || s.doing {
		return nil
	}
	return slices.DeleteFunc(s.kept(), func(a AgentDid) bool { return !f.runs(a.Agent) })
}

// dropStop forgets how the last stop ended, once the person did something else.
func (m *Model) dropStop() {
	if !m.standsDown.doing {
		m.standsDown = fleetStop{}
	}
}

// standDownRows is f's overview while it stops: each agent that ran, down once
// it runs no more, as its work was last read.
func (m *Model) standDownRows(f Fleet, s *fleetStop) []widgets.PanelRow {
	width := 0
	for _, a := range s.ran {
		width = max(width, ansi.StringWidth(a))
	}
	rows := []widgets.PanelRow{{}, {Text: "Standing " + f.Name + " down", Says: true}, {}}
	var up []string
	add := func(agent, mark, says string) {
		rows = append(rows, widgets.PanelRow{Text: padTo(agent, width) + "   " + mark + " " + says})
	}
	for _, a := range s.ran {
		if f.runs(a) {
			up = append(up, a)
			continue
		}
		add(a, markDone, m.work.of[a].says())
	}
	for _, r := range f.Runs {
		if !slices.Contains(up, r.Agent) {
			continue
		}
		says := "standing down"
		if r.State != wordIdle {
			says = "finishing its turn, then it stands down"
		}
		add(r.Agent, markDoing, says)
	}
	rows = append(rows, widgets.PanelRow{})
	rows = append(rows, m.says("Nothing restarts until you start it.", false)...)
	switch len(up) {
	case 0:
		return rows
	case 1:
		return append(rows, m.says("You can quit: "+up[0]+" finishes on its own.", false)...)
	}
	return append(rows, m.says("You can quit: "+some(up)+" finish on their own.", false)...)
}

// wordIdle is the state of an agent at its prompt.
const wordIdle = "idle"

// stoppedRows is what f's overview says of a stop that ended, over its actions.
func (m *Model) stoppedRows(s *fleetStop) []widgets.PanelRow {
	if s.told != "" {
		return m.says(s.told, false)
	}
	says := "Stopped at " + s.at.Format("15:04") + "."
	if m.allSaved(s) {
		says += " " + allSaved
	}
	rows := m.marked(markDone, says)
	if on := m.soon.soon.AtLogin; m.soon.ok && m.soon.fleet == s.fleet && on != nil && !*on && m.world.open() == 0 && m.world.Engine == EngineUp {
		rows = append(rows, m.says("The Engine stops too once you quit, since nothing else needs it.", false)...)
	}
	return rows
}

// allSaved is whether the work of every agent that s put down was read with
// nothing unsaved.
func (m *Model) allSaved(s *fleetStop) bool {
	n := 0
	for _, a := range s.agents {
		if a.Result == AgentDown && slices.Contains(s.ran, a.Agent) {
			if n++; !m.work.of[a.Agent].saved() {
				return false
			}
		}
	}
	return n > 0
}

// keptRows is f's overview where a stop left agents running: who stood down, who
// didn't and why, and what a person can do, the row that changes nothing first.
func (m *Model) keptRows(f Fleet, s *fleetStop, kept []AgentDid) []widgets.PanelRow {
	var says []widgets.PanelRow
	down := 0
	for _, a := range s.agents {
		if a.Result == AgentDown && slices.Contains(s.ran, a.Agent) {
			down++
		}
	}
	if down > 0 {
		line := strconv.Itoa(down) + " stood down."
		if m.allSaved(s) {
			line = strconv.Itoa(down) + downSaved
		}
		says = append(says, m.marked(markDone, line)...)
	}
	for _, a := range kept {
		why := a.Why
		if why == "" {
			why = "didn't stand down, and why was not read"
		}
		says = append(says, m.marked(markFailed, a.Agent+" "+why+". "+keepsRunning)...)
	}
	return spaced(m.leftRows(), says, m.keptPickRows(f, s, kept))
}

// keptPickRows is the rows of that overview that select.
func (m *Model) keptPickRows(f Fleet, s *fleetStop, kept []AgentDid) []widgets.PanelRow {
	var rows []widgets.PanelRow
	on, _ := m.overOn()
	for _, p := range m.keptPicks(f) {
		text, about := "Leave it running", "its work is kept"
		if len(kept) > 1 {
			text, about = "Leave them running", "their work is kept"
		}
		switch p.kind { //nolint:exhaustive // keptPicks makes these alone
		case overTalk:
			if text, about = "Talk to "+p.run, ""; p.run == kept[0].Agent {
				about = s.in
			}
		case overPause:
			if text, about = "Pause it", "closes it; keeps its folder and conversation"; len(kept) > 1 {
				text = "Pause " + p.run
			}
		}
		if about != "" {
			text = padTo(text, endAt) + about
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: on.key() == p.key()})
	}
	return rows
}

// keptPicks is those rows that select.
func (m *Model) keptPicks(f Fleet) []overPick {
	kept := m.stopKept(f)
	if len(kept) == 0 {
		return nil
	}
	out := []overPick{{kind: overLeave}}
	_, enters := m.hand.(Enterer)
	for _, a := range kept[:min(len(kept), failedShown)] {
		if enters {
			out = append(out, overPick{kind: overTalk, run: a.Agent})
		}
		out = append(out, overPick{kind: overPause, run: a.Agent})
	}
	return out
}

// pauseKept pauses agent, one a stop left running, from its own screen, which says
// how that ended.
func (m *Model) pauseKept(agent string) tea.Cmd {
	open := m.openAgentIn(m.fleet, agent)
	return tea.Batch(open, m.doTo(actPause, "Pausing "+agent+"…", m.lineOf(names.Park, agent)))
}
