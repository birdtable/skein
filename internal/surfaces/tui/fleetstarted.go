package tui

// How a fleet's start ended, agent by agent: who is up and who didn't start and
// why, with the rows that follow from it, until the overview is left or
// something else is done.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// An AgentDid is what a fleet's start came to for one agent.
type AgentDid struct {
	Agent  string
	Result AgentResult
	Why    string // of one that didn't start, "" where it was not read
}

// An AgentResult is how one agent's start ended.
type AgentResult int

// The results. Waits is the zero value: one skein said nothing else of is not up.
const (
	AgentWaits AgentResult = iota
	AgentStarted
	AgentResumed
	AgentFailed
	AgentDown // a stop's: it stood down
	AgentKept // a stop's: it runs on
)

// A fleetEnd is how the last start of fleet ended: what came of each agent, who
// was to follow a lead, and the agent a person is offered to talk to, with the
// program that holds its session, "" until that is read. Its first row stays
// selected until the person has moved the selection.
type fleetEnd struct {
	fleet  string
	agents []AgentDid
	then   []Behind
	talk   string
	in     string
	moved  bool
}

// failedShown is how many agents that didn't start have their reason and rows
// each; the rest are named together.
const failedShown = 2

// talkMsg is agent of fleet as read once the fleet's start ended.
type talkMsg struct{ read AgentRead }

// endedFor is how msg's start ended for each agent, nil where it started and
// failed none, whose closing words say it whole.
func (m *Model) endedFor(msg engineMsg) *fleetEnd {
	up := func(a AgentDid) bool { return a.Result == AgentStarted || a.Result == AgentResumed }
	end := &fleetEnd{fleet: msg.of, agents: msg.did.Agents}
	if m.following.fleet == msg.of {
		end.then = m.following.plan.Then
	}
	if at := slices.IndexFunc(end.agents, up); at >= 0 {
		end.talk = end.agents[at].Agent
	} else if !slices.ContainsFunc(end.agents, func(a AgentDid) bool { return a.Result == AgentFailed }) {
		return nil
	}
	return end
}

// readTalk reads who holds the session of the agent end offers to talk to.
func (m *Model) readTalk(end *fleetEnd) tea.Cmd {
	src, ctx := m.agentSrc, m.ctx
	if _, can := m.hand.(Enterer); !can || src == nil || ctx == nil || end.talk == "" {
		return nil
	}
	fleet, name := end.fleet, end.talk
	return func() tea.Msg { return talkMsg{read: src.Agent(ctx, fleet, name)} }
}

// seeTalk takes that agent as read, where the start's end is still said.
func (m *Model) seeTalk(msg talkMsg) {
	if end := m.engine.end; end != nil && end.fleet == msg.read.Fleet && end.talk == msg.read.Name {
		end.in = msg.read.session()
	}
	if s := &m.standsDown; s.fleet == msg.read.Fleet && len(s.kept()) > 0 && s.kept()[0].Agent == msg.read.Name {
		s.in = msg.read.session()
	}
	if r := &m.run; r.sent && r.fleet == msg.read.Fleet && r.agent == msg.read.Name {
		r.in = msg.read.session()
	}
}

// session is where r's session is, in a few words: its program's tab, or the
// keys that come back from it. "" where neither was read.
func (r AgentRead) session() string {
	if r.In != "" && r.NoWay == "" && r.Back == "" {
		return r.In + ", tab " + r.Name
	}
	if r.In == "" {
		return ""
	}
	return r.way()
}

// endOn is how the start of f ended, nil where it is not said on its overview.
func (m *Model) endOn(f Fleet) *fleetEnd {
	if end := m.engine.end; end != nil && end.fleet == f.Name && m.engine.told != "" && !m.engine.doing {
		return end
	}
	return nil
}

// failed is the agents of the end that didn't start and still don't run in f.
func (e *fleetEnd) failed(f Fleet) []AgentDid {
	if e == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(e.agents), func(a AgentDid) bool { return a.Result != AgentFailed || f.runs(a.Agent) })
}

// runs is whether agent of f runs, as last read.
func (f Fleet) runs(agent string) bool {
	return slices.ContainsFunc(f.Runs, func(r AtWork) bool { return r.Agent == agent })
}

// endPicks is the rows the start's end adds to f's overview.
func (m *Model) endPicks(f Fleet) []overPick {
	end := m.endOn(f)
	if end == nil {
		return nil
	}
	var out []overPick
	for i, a := range end.failed(f) {
		if i == failedShown {
			break
		}
		if m.hand != nil && m.ctx != nil {
			out = append(out, overPick{kind: overTry, run: a.Agent})
		}
		if m.hasScreen(Need{Fleet: f.Name, Agent: a.Agent}) {
			out = append(out, overPick{kind: overLog, run: a.Agent})
		}
	}
	if _, can := m.hand.(Enterer); can && f.runs(end.talk) {
		out = append(out, overPick{kind: overTalk, run: end.talk})
	}
	return out
}

// openEnd is ↵ on such a row, false on any other.
func (m *Model) openEnd() (tea.Cmd, bool) {
	p, _ := m.overOn()
	switch p.kind { //nolint:exhaustive // the other rows open by themselves
	case overAct:
		if p.act.stops {
			return m.stopFleet(), true
		}
	case overLeave:
		m.dropStop()
		return nil, true
	case overPause:
		return m.pauseKept(p.run), true
	case overTry:
		if m.run.doing != "" {
			return nil, true
		}
		return m.ask(p.run), true
	case overLog:
		m.openAgentIn(m.fleet, p.run)
		m.one.logs = true
		return m.readAgent(), true
	case overTalk:
		in, ok := m.hand.(Enterer)
		if !ok {
			return nil, true
		}
		m.err = ""
		return tea.Exec(in.Enter(m.ctx, m.fleet, p.run), func(err error) tea.Msg { return enteredMsg{err: err} }), true
	}
	return nil, false
}

// rowVerb is the key bar's word for ↵ on such a row, "" on any other.
func (m *Model) rowVerb() string {
	p, _ := m.overOn()
	if p.kind == overAct && p.act.stops && m.canStop() {
		return p.act.verb
	}
	return map[overKind]string{overTry: "try", overLog: "show", overTalk: VerbTalk, overLeave: wordLeave, overPause: names.Last(names.Park)}[p.kind]
}

// endRows is how f's start ended, in words, and the rows that follow from it.
func (m *Model) endRows(f Fleet, end *fleetEnd) (says, picks []widgets.PanelRow) {
	failed := end.failed(f)
	var more []string
	for i, a := range failed {
		if i >= failedShown {
			more = append(more, a.Agent)
			continue
		}
		why := strings.TrimRight(a.Why, ".")
		if why == "" {
			why = "why was not read"
		}
		says = append(says, m.marked(markFailed, a.Agent+" didn't start: "+why+". Nothing changed for "+a.Agent+", so trying again is safe.")...)
	}
	if len(more) > 0 {
		says = append(says, m.marked(markFailed, some(more)+" didn't start either.")...)
	}
	says = append(says, m.marked(markDone, end.upSays(f))...)
	if len(failed) == 0 && f.Keeps == KeepsYes {
		says = append(says, m.marked(" ", "Crashes restart until you stop it.")...)
	}
	on, _ := m.overOn()
	for _, p := range m.endPicks(f) {
		text, about := "", ""
		switch p.kind { //nolint:exhaustive // endPicks makes these alone
		case overTry:
			text = "Try " + p.run + " again"
		case overLog:
			text, about = p.run+"'s log …", "the last 20 lines"
		case overTalk:
			text, about = "Talk to "+p.run, end.in
		}
		if about != "" {
			text = padTo(text, endAt) + about
		}
		picks = append(picks, widgets.PanelRow{Text: text, Sel: on.key() == p.key()})
	}
	return says, picks
}

// endAt is where what is said of such a row starts.
const endAt = 28

// marked is text after mark, its other lines under its own first word; nothing
// for no text.
func (m *Model) marked(mark, text string) []widgets.PanelRow {
	if text == "" {
		return nil
	}
	narrow := *m
	narrow.width -= 2
	rows := narrow.says(text, false)
	for i := range rows {
		lead := "  "
		if i == 0 {
			lead = mark + " "
		}
		rows[i].Text = lead + rows[i].Text
	}
	return rows
}

// upSays is who of f the start brought up, those that followed a lead since
// among them, and who still waits for one.
func (e *fleetEnd) upSays(f Fleet) string {
	var up []string
	for _, a := range e.agents {
		switch a.Result {
		case AgentStarted:
			up = append(up, a.Agent)
		case AgentResumed:
			up = append(up, a.Agent+" (it resumed its conversation)")
		case AgentWaits, AgentFailed:
			if f.runs(a.Agent) {
				up = append(up, a.Agent)
			}
		case AgentDown, AgentKept: // a stop's
		}
	}
	var leads []string
	behind := map[string][]string{}
	for _, b := range e.then {
		if f.runs(b.Agent) {
			if !slices.ContainsFunc(e.agents, func(a AgentDid) bool { return a.Agent == b.Agent }) {
				up = append(up, b.Agent) // it followed since
			}
			continue
		}
		if behind[b.Lead] == nil {
			leads = append(leads, b.Lead)
		}
		behind[b.Lead] = append(behind[b.Lead], b.Agent)
	}
	says := ""
	if len(up) > 0 {
		says = "Started " + listed(up) + "."
	}
	for _, l := range leads {
		wait := " waits for "
		if len(behind[l]) > 1 {
			wait = " wait for "
		}
		says = strings.TrimSpace(says + " " + some(behind[l]) + wait + l + ".")
	}
	return says
}

// worldBut is what was read less the needs that the start's end on f's
// overview says already: those of the agents it failed for.
func (m *Model) worldBut(f Fleet) World {
	w, failed := m.world, m.endOn(f).failed(f)
	if len(failed) == 0 {
		return w
	}
	w.Needs = slices.DeleteFunc(slices.Clone(w.Needs), func(n Need) bool {
		return n.Fleet == f.Name && slices.ContainsFunc(failed, func(a AgentDid) bool { return a.Agent == n.Agent })
	})
	return w
}

// startBroke is whether the overview on show says that an agent didn't start.
func (m *Model) startBroke() bool {
	f, ok := m.world.find(m.fleet)
	return ok && m.screen == ScreenFleet && len(m.endOn(f).failed(f)) > 0
}

// startedOverview is f's overview while how its start ended is said.
func (m *Model) startedOverview(f Fleet, end *fleetEnd) []widgets.PanelRow {
	says, picks := m.endRows(f, end)
	on, _ := m.overOn()
	acts := m.actionRows(f, func(a action) bool { return on.kind == overAct && on.act.opens == a.opens }, endAt)
	var top []widgets.PanelRow
	if s, ok := m.fleetStart(); ok {
		top = m.fleetStartRows(f, s, on.kind == overTop)
	}
	needy, running := m.agentRowsOf(f)
	if len(picks) == 0 {
		return spaced(m.leftRows(), says, top, needy, running, acts)
	}
	return spaced(m.leftRows(), says, slices.Concat(top, picks, acts), needy, running)
}

// typedOnEnd is the command of the row selected where it is not the
// overview's own.
func (m *Model) typedOnEnd() string {
	p, ok := m.overOn()
	switch {
	case ok && p.kind == overTry:
		return asTyped(m.lineOf(names.Start, p.run))
	case ok && p.kind == overPause:
		return asTyped(m.lineOf(names.Park, p.run))
	case ok && p.kind == overAct && p.act.stops, m.stops():
		return m.fleetTyped(names.Down)
	}
	return ""
}
