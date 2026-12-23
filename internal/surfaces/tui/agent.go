package tui

// An agent's screen: what it asks or is held at, then a row for each thing a
// person can do to it. A note reaches an agent at its prompt and one that
// asked a question skein kept; one held in a dialog takes keys alone, so its
// one row is its session.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// Wait is what a running agent waits on, by what reaches it.
type Wait int

// The waits. Unread is the zero value: an agent whose state was not read is
// never at its prompt (R5).
const (
	WaitUnread Wait = iota
	WaitNone        // in a turn
	WaitPrompt      // idle at its prompt, where a note reaches it
	WaitDialog      // held in a dialog, which takes keys and no note
)

// An AgentRead is one agent as its screen reads it. Place is who it leads or
// reports to. Holds is the dialog it is held at. Question is the question skein
// kept for a person, still open, Ask the key its answer names, and QuestionWhy
// why that was not read. Stalled is what of its has stalled, and Needs what else
// of it needs a person: a start held at a limit, a stand-down it refused. RoomFor is
// "" where it was not paused for room, or that was not read. In is the
// launcher that holds its session, Back the keys that come back from there,
// "" where it opens in a window of its own, and NoWay why skein can't take a
// person in. A part nil or "" was not read.
type AgentRead struct {
	Fleet, Name, Kind, Place string
	Status                   Status
	Wait                     Wait
	Holds                    string
	Since                    *time.Time
	Question, Ask            string
	Asked                    *time.Time
	QuestionWhy              string
	Stalled, Needs           string
	RoomFor                  string // the agent it was paused to make room for
	Up                       *time.Time
	Context                  *int // how full its context is, in percent
	Account                  string
	In, Back, NoWay          string
	At                       time.Time
	Read                     bool
	Why                      string
}

// An AgentLog is the last lines of an agent's session, oldest first, or why
// they could not be read.
type AgentLog struct {
	Lines []string
	Read  bool
	Why   string
}

// An AgentSource reads one agent and its log. The command wires it; a test
// hands one in.
type AgentSource interface {
	Agent(ctx context.Context, fleet, name string) AgentRead
	Log(ctx context.Context, fleet, name string) AgentLog
}

// Opening is m reading an agent through src when its screen opens, under the
// context Reading gave. With none, no agent has a screen.
func (m *Model) Opening(src AgentSource) *Model {
	m.agentSrc = src
	return m
}

// agentPage is the agent's screen on show: the agent, as last read, the row
// selected, the note being typed, the question it was begun under, and its log.
type agentPage struct {
	name   string
	from   Screen // the screen esc goes back to
	read   AgentRead
	sel    agentAct
	typing bool
	text   string
	ask    string // the key a reply answers, "" for a note that answers none
	logs   bool   // its log is open
	log    AgentLog
}

// agentMsg and agentLogMsg are an agent, and its log, as read.
type agentMsg struct{ read AgentRead }

type agentLogMsg struct {
	fleet, name string
	log         AgentLog
}

// openAgent is name's screen, reading it.
func (m *Model) openAgent(name string) tea.Cmd {
	m.one = agentPage{name: name, from: m.screen}
	m.screen = ScreenAgent
	return m.readAgent()
}

// readAgent is the command that reads the agent on show, and its log while
// that is open.
func (m *Model) readAgent() tea.Cmd {
	src, parent, fleet, name := m.agentSrc, m.ctx, m.fleet, m.one.name
	if src == nil || parent == nil {
		return nil
	}
	read := func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return agentMsg{read: src.Agent(ctx, fleet, name)}
	}
	if !m.one.logs {
		return read
	}
	return tea.Batch(read, func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return agentLogMsg{fleet: fleet, name: name, log: src.Log(ctx, fleet, name)}
	})
}

// seeAgent takes r where its agent is still the one on show. A note being
// typed is kept while a note still reaches the agent, and while it does not:
// the row it is typed on goes, and the text waits for it.
func (m *Model) seeAgent(r AgentRead) {
	if m.screen != ScreenAgent || r.Fleet != m.fleet || r.Name != m.one.name {
		return
	}
	m.one.read = r
	if rows := m.agentRows(); m.one.typing && !slices.ContainsFunc(rows, func(a agentRow) bool { return a.act == m.one.sel }) {
		m.one.typing = false
	}
}

// seeAgentLog takes a log where its agent is still the one on show.
func (m *Model) seeAgentLog(msg agentLogMsg) {
	if m.screen == ScreenAgent && msg.fleet == m.fleet && msg.name == m.one.name {
		m.one.log = msg.log
	}
}

// agentAct is what a row of an agent's screen does.
type agentAct int

const (
	actNone agentAct = iota
	actReply
	actNudge
	actEnter
	actLog
	actPause
	actStop
	actStart
)

// agentRow is one row of an agent's screen: what it does, its words, what it
// comes to in a few words after them, and the verb the key bar gives ↵ on it.
type agentRow struct {
	act               agentAct
	label, says, verb string
}

// agentRows is what a person can do to the agent on show, in order. In a
// dialog it is the session alone, and a stalled one is nudged, looked at or
// paused.
func (m *Model) agentRows() []agentRow {
	r := m.one.read
	if !r.Read {
		return nil
	}
	reads := "a note; " + r.Name + " reads it when it next stops"
	enter := agentRow{actEnter, "Talk to it in its session", r.way(), VerbTalk}
	log := agentRow{actLog, "Its log …", "the last 20 lines", "show"}
	pause := agentRow{actPause, "Pause", "closes it; work and conversation kept", names.Last(names.Park)}
	switch {
	case r.Status == StatusUnread:
		return []agentRow{log}
	case r.Status != StatusRunning:
		return []agentRow{{actStart, "Start it …", "at once, or shows what holds it", VerbStart}, log}
	case r.Wait == WaitDialog:
		enter.label, enter.verb = "Answer in its session", VerbAnswer
		return []agentRow{enter}
	case r.Stalled != "":
		return []agentRow{{actNudge, "Nudge it …", reads, "nudge"}, log, pause}
	}
	var out []agentRow
	if r.Wait == WaitPrompt || r.Question != "" {
		out = append(out, agentRow{actReply, "Reply here …", reads, "reply"})
	}
	if r.Question != "" {
		enter.label, enter.verb = "Answer in its session", VerbAnswer
	}
	out = append(out, enter, log)
	if r.Wait == WaitPrompt {
		out = append(out, pause) // a pause never cuts a turn, so it is not offered in one
	}
	return append(out, agentRow{actStop, "Stop", "closes it once its work is saved", names.Last(names.Stop)})
}

// way is how a person gets to r's session and back.
func (r AgentRead) way() string {
	switch {
	case r.NoWay != "":
		return "skein can't take you there: ↵ says how"
	case r.Back == "":
		return r.In + ", in its own window"
	}
	return r.In + "; " + r.Back + " comes back here"
}

// agentAt is the row selected, -1 for none: the one chosen, else the first.
func (m *Model) agentAt(rows []agentRow) int {
	at := slices.IndexFunc(rows, func(r agentRow) bool { return r.act == m.one.sel })
	return max(at, min(len(rows), 1)-1)
}

// onRow is the row selected, false on another screen, over the log or with
// none.
func (m *Model) onRow() (agentRow, bool) {
	rows := m.agentRows()
	if m.screen != ScreenAgent || m.one.logs || len(rows) == 0 {
		return agentRow{}, false
	}
	return rows[m.agentAt(rows)], true
}

// agentTitle is the panel's title on an agent's screen.
func (m *Model) agentTitle() string {
	if m.one.logs {
		return m.one.name + " › Its log"
	}
	return m.one.name
}

// agentEdge is the agent's state in a person's words, on the panel's edge.
func (m *Model) agentEdge() string {
	r := m.one.read
	switch {
	case !r.Read && r.Why == "":
		return wordReading
	case !r.Read:
		return wordUnread
	case r.Status == StatusRunning && (r.Wait == WaitDialog || r.Question != "" || r.Stalled != ""), r.Needs != "":
		return "needs you"
	}
	return map[Status]string{StatusRunning: wordRunning, StatusDown: wordDown, StatusQueued: wordQueued, StatusOff: wordOff, StatusHeld: wordOff, StatusUnread: wordUnread}[r.Status]
}

// agentPanel is an agent's screen in n lines.
func (m *Model) agentPanel(n int) []widgets.PanelRow {
	r := m.one.read
	switch {
	case m.one.logs:
		return m.logRows(n)
	case !r.Read && r.Why != "":
		return m.wrap("Couldn't read "+m.one.name+": "+r.Why, false)
	case !r.Read:
		return []widgets.PanelRow{{Text: wordReading, Dim: true}}
	}
	var who []string
	for _, w := range []string{r.Name, r.Kind, r.Place} {
		if w != "" {
			who = append(who, w)
		}
	}
	out := m.wrap(strings.Join(who, " · "), false)
	for _, l := range r.words() {
		out = append(out, m.wrap(l, false)...)
	}
	out = append(append(out, widgets.PanelRow{}), m.actRows()...)
	if words := m.toldWords(); len(words) > 0 && m.onRun() {
		out = append(append(out, widgets.PanelRow{}), m.wrap(strings.Join(words, " "), false)...)
	}
	if told := m.deedRows(); len(told) > 0 {
		out = append(append(out, widgets.PanelRow{}), told...)
	}
	if r.Status == StatusRunning {
		out = append(append(out, widgets.PanelRow{}), m.wrap(r.facts(), true)...)
	}
	return out
}

// actRows is the rows that select, or the note as it is typed in the place of
// its row, its end in sight.
func (m *Model) actRows() []widgets.PanelRow {
	rows := m.agentRows()
	at, width := m.agentAt(rows), 0
	for _, a := range rows {
		width = max(width, ansi.StringWidth(a.label))
	}
	out := make([]widgets.PanelRow, len(rows))
	for i, a := range rows {
		text := padTo(a.label, width) + "   " + a.says
		if i == at && m.one.typing {
			room := max(m.width-8, 1)
			text = "“" + m.one.text + "▏"
			if over := ansi.StringWidth(text) - room; over > 0 {
				text = "…" + ansi.TruncateLeft(text, over+1, "")
			}
		}
		out[i] = widgets.PanelRow{Text: text, Sel: i == at}
	}
	return out
}

// words is what r says of itself first: what it asks and since when, what it
// is held at, or what stalled.
func (r AgentRead) words() []string {
	ago := func(at *time.Time) string {
		if at == nil || r.At.IsZero() {
			return ""
		}
		if d := r.At.Sub(*at); d >= time.Minute {
			return "   " + age(d) + " ago"
		}
		return "   just now"
	}
	var out []string
	if r.Status == StatusRunning && r.Wait == WaitDialog {
		out = append(out, "held at "+r.Holds+", which only its session takes"+ago(r.Since))
	}
	if r.Stalled != "" {
		out = append(out, r.Stalled)
	}
	if r.Needs != "" {
		out = append(out, r.Needs)
	}
	if r.RoomFor != "" {
		out = append(out, "Paused to make room for "+r.RoomFor+".")
	}
	if r.Question != "" {
		out = append(out, "asks: “"+r.Question+"”"+ago(r.Asked))
	}
	if r.QuestionWhy != "" {
		out = append(out, "Whether it asked you something is unread: "+r.QuestionWhy)
	}
	return out
}

// facts is since when r runs, how full its context is and its account, each
// unread where it was not read (R5).
func (r AgentRead) facts() string {
	up, full, account := "up since "+wordUnread, "its context "+wordUnread, "its account "+wordUnread
	if r.Up != nil {
		at := r.Up.Local()
		up = "up since " + at.Format("15:04")
		if at.Format(time.DateOnly) != r.At.Local().Format(time.DateOnly) {
			up = "up since " + at.Format("2 Jan 15:04")
		}
	}
	if r.Context != nil {
		full = "its context " + strconv.Itoa(*r.Context) + "% full"
	}
	if r.Account != "" {
		account = "on " + r.Account
	}
	return up + " · " + full + " · " + account
}

// logRows is the end of the agent's log in n lines, the newest last.
func (m *Model) logRows(n int) []widgets.PanelRow {
	l := m.one.log
	switch {
	case !l.Read && l.Why != "":
		return m.wrap("Couldn't read its log: "+l.Why, false)
	case !l.Read:
		return []widgets.PanelRow{{Text: wordReading, Dim: true}}
	case len(l.Lines) == 0:
		return []widgets.PanelRow{{Text: "Its session has done nothing yet.", Dim: true}}
	}
	lines := l.Lines[max(len(l.Lines)-max(n, 1), 0):]
	out := make([]widgets.PanelRow, len(lines))
	for i, t := range lines {
		out[i] = widgets.PanelRow{Text: t}
	}
	return out
}
