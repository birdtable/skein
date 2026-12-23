package tui

import (
	"slices"
	"strconv"
)

// An overPick is one row of a fleet's overview that a person can select. kind
// says what it is, and the field of that kind what it is about.
type overPick struct {
	kind  overKind
	need  Need
	run   string // the agent that runs
	act   action
	group string // of overOthers, "" for them all
}

type overKind int

// The overview's rows, by what they are.
const (
	overTop    overKind = iota // the Engine's start, or the fleet's
	overEngine                 // the Engine's page, which says why the queue stopped
	overNeed                   // what needs a person
	overRun                    // an agent that runs
	overOthers                 // the agents that don't run, in one row
	overAct                    // an action
	overTry                    // a start that failed, made again
	overLog                    // that agent's log
	overLeave                  // a stop left it running, and so it stays
	overPause                  // that agent, paused
	overTalk                   // the session of an agent a start brought up
)

// overPicks is the rows of the overview on show that select, in the order they
// are drawn. Every other answer about the selection is read from it.
func (m *Model) overPicks() []overPick {
	f, ok := m.world.find(m.fleet)
	if !ok || m.follows() || m.stops() { // a start or a stop under way has nothing to choose
		return nil
	}
	if kept := m.keptPicks(f); kept != nil {
		return kept
	}
	var top, agents, acts []overPick
	if m.topRow() == 1 {
		top = append(top, overPick{kind: overTop})
	}
	w := m.worldBut(f)
	for _, n := range w.needsOf(f.Name) {
		agents = append(agents, overPick{kind: overNeed, need: n})
	}
	for _, r := range w.quietRuns(f) {
		agents = append(agents, overPick{kind: overRun, run: r.Agent})
	}
	for _, g := range m.otherGroups(f) {
		agents = append(agents, overPick{kind: overOthers, group: g.key})
	}
	for _, a := range m.actionsOf(f) {
		acts = append(acts, overPick{kind: overAct, act: a})
	}
	if picks := m.endPicks(f); len(picks) > 0 { // with none, an action is not what ↵ falls on first
		return slices.Concat(top, picks, acts, agents)
	}
	if m.queueStopped(f) {
		return slices.Concat(top, []overPick{{kind: overEngine}}, acts, agents)
	}
	return slices.Concat(top, agents, acts)
}

// key is p by name, so a selection outlives a reading that moves it.
func (p overPick) key() string {
	switch p.kind {
	case overNeed:
		return p.need.key()
	case overRun:
		return "run " + p.run
	case overAct:
		return "opens " + strconv.Itoa(int(p.act.opens))
	case overTop:
		return "top"
	case overEngine:
		return "engine"
	case overOthers:
	case overTry:
		return "try " + p.run
	case overLog:
		return "log " + p.run
	case overLeave:
		return wordLeave
	case overPause:
		return "pause " + p.run
	case overTalk:
		return "talk " + p.run
	}
	return "others" + p.group
}

// agent is the agent p is about, "" for none.
func (p overPick) agent() string {
	if p.kind == overNeed {
		return p.need.Agent
	}
	return p.run
}

// overOn is the overview's selected row, false for none or on another screen.
func (m *Model) overOn() (overPick, bool) {
	p, ok := m.overKept()
	if m.screen != ScreenFleet {
		return overPick{}, false
	}
	return p, ok
}

// overKept is that row while a screen the overview opened is on show too, which
// esc leaves for it.
func (m *Model) overKept() (overPick, bool) {
	ps := m.overPicks()
	if m.act < 0 || m.act >= len(ps) {
		return overPick{}, false
	}
	return ps[m.act], true
}

// overFind is where p is now: its own row, else another of the same agent, and
// -1 where neither is left.
func (m *Model) overFind(p overPick) int {
	ps := m.overPicks()
	if at := slices.IndexFunc(ps, func(q overPick) bool { return q.key() == p.key() }); at >= 0 || p.agent() == "" {
		return at
	}
	return slices.IndexFunc(ps, func(q overPick) bool { return q.agent() == p.agent() })
}

// acts is how many rows of the overview on show select.
func (m *Model) acts() int { return len(m.overPicks()) }

// opens is the screen ↵ opens from the overview's selected row, and whether
// it opens one: a need has a verb of its own (needVerb), and an agent that runs
// opens only where it has a screen here.
func (m *Model) opens() (Screen, bool) {
	p, ok := m.overOn()
	if !ok {
		return ScreenFleets, false
	}
	switch p.kind {
	case overAct:
		return p.act.opens, !p.act.stops
	case overOthers:
		return ScreenAgents, true
	case overEngine:
		return ScreenMac, true
	case overRun:
		return ScreenAgent, m.hasScreen(Need{Fleet: m.fleet, Agent: p.run})
	case overTop, overNeed, overTry, overLog, overTalk, overLeave, overPause:
	}
	return ScreenFleets, false
}

// openVerb is the key bar's word for ↵ on that row.
func (m *Model) openVerb() string {
	if p, _ := m.overOn(); p.kind == overAct {
		return p.act.verb
	}
	return wordOpen
}
