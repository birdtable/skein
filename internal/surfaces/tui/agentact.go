package tui

// What an agent's screen does: a note, a visit to its session, its log, a
// pause, a stop and a start, each the command a person types. One runs at a
// time, and how it ended is said on the agent's screen, or on the screen the
// person left it for.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A deed is one act on an agent from ↵ to its end: what is done now, "" once
// it ended, and how that went.
type deed struct {
	fleet, name string
	act         agentAct
	doing, told string
}

// deedMsg is how the deed under way ended.
type deedMsg struct {
	deed deed
	did  Did
}

// nudge is the note a stalled agent's nudge opens on, for a person to send or
// write over.
const nudge = "Are you stuck? Look at what runs, end it if it hangs, and say where you are."

// chooseAct is ↵ on an agent's screen.
func (m *Model) chooseAct() tea.Cmd {
	row, ok := m.onRow()
	if !ok || !m.canDo(row.act) {
		return nil
	}
	m.one.sel = row.act
	switch row.act {
	case actReply, actNudge:
		if m.one.text == "" && row.act == actNudge {
			m.one.text = nudge
		}
		m.one.typing, m.one.ask = true, m.one.read.Ask
	case actEnter:
		return m.enter()
	case actLog:
		m.one.logs, m.one.log = true, AgentLog{}
		return m.readAgent()
	case actPause:
		return m.doTo(actPause, "Pausing "+m.one.name+"…", m.lineOf(names.Park, m.one.name))
	case actStop:
		return m.doTo(actStop, "Stopping "+m.one.name+"…", m.lineOf(names.Stop, m.one.name))
	case actStart:
		name := m.one.name
		if m.hand != nil && m.ctx != nil && m.run.doing == "" {
			return m.ask(name) // this agent, never the list again
		}
		cmd := m.startOn(m.fleet)
		m.pickNext, m.startOpenedFrom = name, ScreenAgent
		m.opened = &Hit{Fleet: m.fleet, Agent: name} // its overview names it, where it runs by then
		return cmd
	case actNone:
	}
	return nil
}

// canDo is whether ↵ on the row for act does it: its log and its start's
// screen always open, and the rest wait for a hand, and for the act before.
func (m *Model) canDo(act agentAct) bool {
	if _, can := m.hand.(Enterer); act == actEnter && !can {
		return false
	}
	return act == actLog || act == actStart || m.hand != nil && m.ctx != nil && m.deed.doing == ""
}

// doTo runs line as act on the agent on show, saying so while it does.
func (m *Model) doTo(act agentAct, doing string, line []string) tea.Cmd {
	m.dropTold()
	m.deed = deed{fleet: m.fleet, name: m.one.name, act: act, doing: doing}
	hand, ctx, d := m.hand, m.ctx, m.deed
	return func() tea.Msg { return deedMsg{deed: d, did: hand.Run(ctx, line)} }
}

// replyLine is the note typed as the command that sends it, and as the answer
// to the question on show when the person began it, not to one asked since. The text is after --,
// so one that opens on a dash is no flag.
func (m *Model) replyLine() []string {
	line := m.lineOf(names.Send, m.one.name)
	if m.one.ask != "" && m.one.sel == actReply {
		line = append(line, "--decides", m.one.ask)
	}
	return append(line, "--", m.one.text)
}

// noteKey takes a key press while a note is typed.
func (m *Model) noteKey(msg tea.KeyPressMsg) tea.Cmd {
	switch keys.Lookup(msg.String(), keys.Typing) {
	case keys.Quit:
		m.quitting = true
		return tea.Quit
	case keys.CloseFind:
		m.one.typing = false
	case keys.Clear:
		m.one.text = ""
	case keys.Backspace:
		if r := []rune(m.one.text); len(r) > 0 {
			m.one.text = string(r[:len(r)-1])
		}
	case keys.Open:
		if m.one.text == "" || !m.canDo(m.one.sel) {
			return nil
		}
		m.one.typing = false
		return m.doTo(m.one.sel, "Sending…", m.replyLine())
	default:
		m.one.text += pasted(msg.Text)
	}
	return nil
}

// didDeed takes how an act ended. A note that was not sent is kept, to send
// again; the agent and its fleet are read again.
func (m *Model) didDeed(msg deedMsg) tea.Cmd {
	d, did := msg.deed, msg.did
	d.doing = ""
	of := map[agentAct]struct{ ok, no, unsure string }{
		actReply: {d.name + " has your note: ", "Your note wasn't sent: ", "skein can't tell yet whether your note was sent: "},
		actPause: {d.name + " is paused. Its files and conversation are kept.", d.name + " wasn't paused: ", "skein can't tell yet whether " + d.name + " is paused: "},
		actStop:  {"Stop " + d.name + ": ", d.name + " wasn't stopped: ", "skein can't tell yet whether " + d.name + " stopped: "},
	}
	act := d.act
	if act == actNudge {
		act = actReply
	}
	switch says := of[act]; {
	case did.OK && act == actPause:
		d.told = says.ok
	case did.OK:
		d.told = says.ok + did.Says
	case did.Unsure:
		d.told = says.unsure + did.Says
	default:
		d.told = says.no + did.Says
	}
	m.deed = d
	if did.OK && act == actReply && m.onDeed() {
		m.one.text = ""
	}
	cmds := []tea.Cmd{m.read(true), m.readRoster()}
	if m.screen == ScreenAgent {
		cmds = append(cmds, m.readAgent())
	}
	return tea.Batch(cmds...)
}

// onRun is whether the agent on show is the one the last start was of.
func (m *Model) onRun() bool {
	return m.screen == ScreenAgent && m.run.agent == m.one.name && m.run.fleet == m.fleet
}

// onDeed is whether the agent on show is the one the deed is about.
func (m *Model) onDeed() bool {
	return m.screen == ScreenAgent && m.deed.name == m.one.name && m.deed.fleet == m.fleet
}

// deedRows is the deed on its own agent's screen, and on another's that one
// still runs, which its rows wait for.
func (m *Model) deedRows() []widgets.PanelRow {
	text := m.deed.told
	if m.deed.doing != "" {
		text = m.deed.doing
	}
	if text == "" || !m.onDeed() && m.deed.doing == "" {
		return nil
	}
	return m.wrap(text, false)
}

// leftDeed is the deed for a screen that is not its agent's, by its fleet
// where that is not the one on show: "" for none.
func (m *Model) leftDeed() string {
	text := m.deed.told
	if m.deed.doing != "" {
		text = m.deed.doing
	}
	if text != "" && (m.screen != ScreenFleet || m.deed.fleet != m.fleet) {
		return m.deed.fleet + ": " + text
	}
	return text
}

// sawDeed forgets how a deed ended, once the person leaves a screen that said
// so; one under way is kept.
func (m *Model) sawDeed() {
	if m.deed.doing == "" {
		m.deed = deed{}
	}
}

// enter takes the person into the agent's session, and the app is drawn again
// on the same screen when they come back, at once where the session has a
// window of its own.
func (m *Model) enter() tea.Cmd {
	r := m.one.read
	in, ok := m.hand.(Enterer)
	if !ok {
		return nil
	}
	m.deed = deed{fleet: m.fleet, name: r.Name, act: actEnter}
	if r.NoWay != "" {
		m.deed.told = "skein can't take you there itself: " + r.NoWay + ". " + m.byHand()
		return nil
	}
	return m.takes(in.Enter(m.ctx, m.fleet, r.Name), func(err error) tea.Msg {
		return enteredMsg{fleet: r.Fleet, name: r.Name, window: r.Back == "", err: err}
	})
}

// byHand is the command a person runs to get to the agent's session.
func (m *Model) byHand() string { return "In another terminal, run " + asTyped(m.enterLine()) + "." }

// enterLine is the command that takes a person into the agent on show.
func (m *Model) enterLine() []string { return m.lineOf(names.Open, m.one.name) }

// agentSaid takes what an agent's screen asked for: the agent as read, its
// log, or how an act on it ended.
func (m *Model) agentSaid(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case agentMsg:
		m.seeAgent(msg.read)
	case agentLogMsg:
		m.seeAgentLog(msg)
	case deedMsg:
		return m.didDeed(msg)
	}
	return nil
}

// entered takes how a visit ended: one that came back says nothing, as the
// person was there, and one that failed said why at the terminal. One begun on
// an overview names no agent, and its failure is the app's to say.
func (m *Model) entered(msg enteredMsg) tea.Cmd {
	if msg.name == "" {
		if msg.err != nil {
			m.err = msg.err.Error()
		}
		return m.read(true)
	}
	m.deed = deed{fleet: msg.fleet, name: msg.name, act: actEnter}
	switch {
	case msg.err != nil:
		m.deed.told = "skein couldn't take you into " + msg.name + "'s session. " + m.byHand()
	case msg.window:
		m.deed.told = msg.name + " is open in its own window."
	}
	return tea.Batch(m.read(true), m.readAgent())
}

// leaveAgent is esc on an agent's screen: its log closes first.
func (m *Model) leaveAgent() {
	if m.one.logs {
		m.one.logs = false
		return
	}
	m.sawDeed()
	if m.run.ended() && m.onRun() {
		m.run = starting{asked: m.run.asked} // its screen said how it went
	}
	m.screen = m.one.from
}

// agentTyped is the command a person types for the row selected.
func (m *Model) agentTyped() string {
	row, ok := m.onRow()
	switch {
	case !ok || row.act == actLog:
		return ""
	case row.act == actPause:
		return asTyped(m.lineOf(names.Park, m.one.name))
	case row.act == actStop:
		return asTyped(m.lineOf(names.Stop, m.one.name))
	case row.act == actStart:
		return asTyped(m.lineOf(names.Start, m.one.name))
	case row.act == actEnter:
		return asTyped(m.enterLine())
	}
	return asTyped(m.lineOf(names.Send, m.one.name))
}

// agentScopes is the keys an agent's screen takes.
func (m *Model) agentScopes() []keys.Scope {
	if m.one.typing {
		return []keys.Scope{keys.Typing}
	}
	out := []keys.Scope{keys.Chosen, keys.Finds, keys.All}
	if row, ok := m.onRow(); ok {
		out = append(out, keys.Rows)
		if m.canDo(row.act) {
			out = append(out, keys.Chooses)
		}
	}
	return out
}

// agentKeys is the key bar's keys for an agent's screen.
func (m *Model) agentKeys() []widgets.Key {
	if m.one.typing {
		return []widgets.Key{{Cap: "↵", Words: names.Last(names.Send)}, {Cap: capEsc, Words: "keep it for later"}}
	}
	out := []widgets.Key{{Cap: capEsc, Words: wordBack}}
	if row, ok := m.onRow(); ok {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true})
		if m.canDo(row.act) {
			out = append(out, widgets.Key{Cap: "↵", Words: row.verb})
		}
	}
	return append(out, widgets.Key{Cap: "/", Words: "find"})
}
