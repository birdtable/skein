package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"
)

// oneAgent is an AgentSource of one agent, and its log.
type oneAgent struct {
	read AgentRead
	log  AgentLog
}

func (o *oneAgent) Agent(context.Context, string, string) AgentRead { return o.read }
func (o *oneAgent) Log(context.Context, string, string) AgentLog    { return o.log }

// hubAt is acme's hub, running, as wait and what a case sets on it say.
func hubAt(wait Wait, set func(*AgentRead)) AgentRead {
	full := 76
	r := AgentRead{Fleet: "acme", Name: "hub", Kind: "orchestrator", Place: "leads every team", Status: StatusRunning, Wait: wait,
		Up: at(-48), Context: &full, Account: "account-4", In: "tmux", Back: "ctrl+b, then d", At: *at(10), Read: true}
	if set != nil {
		set(&r)
	}
	return r
}

// agentModel is the app on r's screen, opened from acme's agents, acting
// through h.
func agentModel(t *testing.T, r AgentRead, h Hand) *Model {
	t.Helper()
	m := treeModel(acmeRoster()).Opening(&oneAgent{read: r, log: AgentLog{Read: true}}).Acting(h)
	m.agents.sel = r.Name
	uitest.Run(uitest.ModelScreen(m), 80, 24)
	if cmd := pressed(m); m.Screen() != ScreenAgent || cmd == nil {
		t.Fatalf("↵ on %s in the tree opens %v:\n%s", r.Name, m.Screen(), m.View())
	}
	m.Update(agentMsg{read: r})
	return m
}

// ends runs cmd and each command its message asks for by itself, but not the
// readings and ticks that follow: what one act comes to.
func ends(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing was asked for")
	}
	m.Update(cmd())
}

// typeIn types text into m, a key a character.
func typeIn(m *Model, text string) {
	for _, r := range text {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// visitingHand is a recordingHand that takes a person into a session, whose
// visit ends on fails.
type visitingHand struct {
	recordingHand
	went  []string
	fails error
}

func (h *visitingHand) Enter(_ context.Context, fleet, agent string) ExecCommand {
	return visited{h: h, to: fleet + "/" + agent}
}

type visited struct {
	noExec
	h  *visitingHand
	to string
}

func (v visited) Run() error {
	v.h.went = append(v.h.went, v.to)
	return v.h.fails
}

// labels is the rows of the agent on show, by their words.
func labels(m *Model) []string {
	var out []string
	for _, r := range m.agentRows() {
		out = append(out, r.label)
	}
	return out
}

// An agent's screen offers what reaches it. A note reaches one at its prompt,
// and one that asked a question skein kept, whatever it does now. One held in
// a dialog offers its session alone, since a note would not be read. A stalled
// one is nudged, looked at or paused. One in a turn is not offered a pause,
// which never cuts a turn, one that doesn't run is started, and one whose
// state was not read is only looked at.
//
// What it costs when this fails: a person types an answer that never reaches
// an agent stuck at a permission prompt, and waits for it.
func TestAnAgentsScreenOffersWhatReachesIt(t *testing.T) {
	t.Parallel()
	question := func(r *AgentRead) { r.Question, r.Ask, r.Asked = "Merge drain 51 now?", "hub|asked", at(-21) }
	for _, c := range []struct {
		name string
		read AgentRead
		rows []string
		says []string
	}{
		{"at its prompt", hubAt(WaitPrompt, nil), []string{"Reply here …", "Talk to it in its session", "Its log …", "Pause", "Stop"}, []string{"hub · orchestrator · leads every team", "tmux; ctrl+b, then d comes back here"}},
		{"asked, in a turn", hubAt(WaitNone, question), []string{"Reply here …", "Answer in its session", "Its log …", "Stop"}, []string{"asks: “Merge drain 51 now?”   31 min ago", "needs you"}},
		{"in a turn", hubAt(WaitNone, nil), []string{"Talk to it in its session", "Its log …", "Stop"}, nil},
		{"in a dialog", hubAt(WaitDialog, func(r *AgentRead) { question(r); r.Holds, r.Since = "a permission prompt", at(-2) }), []string{"Answer in its session"}, []string{"held at a permission prompt, which only its session takes   12 min ago"}},
		{"stalled", hubAt(WaitNone, func(r *AgentRead) { r.Stalled = "its check job has stalled" }), []string{"Nudge it …", "Its log …", "Pause"}, []string{"its check job has stalled", "a note; hub reads it when it next stops"}},
		{"stalled in a dialog", hubAt(WaitDialog, func(r *AgentRead) { r.Stalled, r.Holds = "its check job has stalled", "a question" }), []string{"Answer in its session"}, nil},
		{"state unread", hubAt(WaitUnread, func(r *AgentRead) { r.Status = StatusUnread }), []string{"Its log …"}, []string{"unread"}},
		{"held at a limit", hubAt(WaitUnread, func(r *AgentRead) { r.Status, r.Needs = StatusQueued, "the cap is full" }), []string{"Start it …", "Its log …"}, []string{"the cap is full", "needs you"}},
		{"refused its stand-down", hubAt(WaitPrompt, func(r *AgentRead) { r.Needs = "it has unsaved work" }), []string{"Reply here …", "Talk to it in its session", "Its log …", "Pause", "Stop"}, []string{"it has unsaved work", "needs you"}},
		{"down", hubAt(WaitUnread, func(r *AgentRead) { r.Status = StatusDown }), []string{"Start it …", "Its log …"}, []string{"down"}},
		{"its question unread", hubAt(WaitNone, func(r *AgentRead) { r.QuestionWhy = "the Engine is down" }), []string{"Talk to it in its session", "Its log …", "Stop"}, []string{"Whether it asked you something is unread: the Engine is down"}},
		{"little read", hubAt(WaitNone, func(r *AgentRead) { r.Up, r.Context, r.Account = nil, nil, "" }), []string{"Talk to it in its session", "Its log …", "Stop"}, []string{"up since unread · its context unread · its account unread"}},
	} {
		m := treeModel(acmeRoster()).Opening(&oneAgent{}).Acting(&recordingHand{})
		m.width, m.height = 80, 24
		m.openAgent("hub")
		m.seeAgent(c.read)
		if got := labels(m); !slices.Equal(got, c.rows) {
			t.Errorf("%s: the rows are %q, want %q", c.name, got, c.rows)
		}
		has(t, m.View(), c.says...)
	}
	m := treeModel(acmeRoster()).Opening(&oneAgent{})
	m.width, m.height = 80, 24
	m.openAgent("hub")
	has(t, m.View(), "reading…")
	m.seeAgent(AgentRead{Fleet: "acme", Name: "hub", Why: "its records can't be read"})
	has(t, m.View(), "Couldn't read hub: its records can't be read")
	m.seeAgent(AgentRead{Fleet: "shop", Name: "hub", Read: true, Status: StatusRunning})
	if len(m.agentRows()) != 0 {
		t.Errorf("another fleet's hub is taken for this one's:\n%s", m.View())
	}
}

// The screen as drawn: what the agent asks, a row for each thing a person can
// do and what it comes to, and the command beside the keys.
//
// What it costs when this fails: the screen the design draws is not the one a
// person gets.
func TestAnAgentsScreenAsDrawn(t *testing.T) {
	t.Parallel()
	m := agentModel(t, hubAt(WaitPrompt, func(r *AgentRead) {
		r.Question, r.Ask, r.Asked = "Merge drain 51 now? e2e proved it at 927b3916.", "hub|asked", at(-21)
		r.In, r.Back, r.Up = "Superset", "", nil
	}), &recordingHand{})
	uitest.Golden(t, "agent-80", uitest.Run(uitest.ModelScreen(m), 80, 24).Frame)
}

// A reply is typed on its own row and goes as the answer to the question
// skein kept, the one on show as they began to type and not one asked since,
// its text after --, so a dash or a q in it is text. One that was
// not sent is kept to send again, and one that was is said and cleared.
//
// What it costs when this fails: an answer is lost with the text a person
// typed, or q in a word quits the app.
func TestAReplyIsSentAsTheAnswer(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{Says: "the Engine is down"}, {OK: true, Says: "the note is posted"}}}
	m := agentModel(t, hubAt(WaitPrompt, func(r *AgentRead) { r.Question, r.Ask = "Merge now?", "hub|asked|1" }), h)
	pressed(m)
	typeIn(m, "-yes, q?")
	m.seeAgent(hubAt(WaitPrompt, func(r *AgentRead) { r.Question, r.Ask = "Delete the branch?", "hub|asked|2" }))
	m.Update(tea.PasteMsg{Content: " now\nand more"})
	has(t, m.View(), "“-yes, q? now▏", "↵  send")
	ends(t, m, pressed(m))
	has(t, m.View(), "Your note wasn't sent: the Engine is down")
	m.seeAgent(hubAt(WaitPrompt, func(r *AgentRead) { r.Question, r.Ask = "Merge now?", "hub|asked|1" }))
	pressed(m)
	has(t, m.View(), "“-yes, q? now▏")
	ends(t, m, pressed(m))
	has(t, m.View(), "hub has your note: the note is posted")
	want := "agent send hub --decides hub|asked|1 -- -yes, q? now"
	if len(h.ran) != 2 || h.ran[0] != want || h.ran[1] != want || m.one.text != "" {
		t.Errorf("ran %q and kept %q, want %q twice", h.ran, m.one.text, want)
	}
	pressed(m)
	if cmd := pressed(m); cmd != nil || len(h.ran) != 2 {
		t.Error("an empty reply is sent")
	}
	uitest.Run(uitest.ModelScreen(m), 80, 24, "esc")
	if m.Screen() != ScreenAgent || m.one.typing {
		t.Errorf("esc while typing leaves for %v", m.Screen())
	}
}

// A nudge opens on a note to write over, and is sent only by the second ↵,
// as a note that answers no question.
//
// What it costs when this fails: an agent is told words its person never saw.
func TestANudgeIsShownBeforeItIsSent(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "the note is posted"}}}
	m := agentModel(t, hubAt(WaitNone, func(r *AgentRead) { r.Stalled, r.Ask, r.Question = "its check job has stalled", "k", "?" }), h)
	if cmd := pressed(m); cmd != nil || len(h.ran) != 0 {
		t.Fatalf("the first ↵ sends %q", h.ran)
	}
	has(t, m.View(), "say where you are.▏")
	ends(t, m, pressed(m))
	if len(h.ran) != 1 || h.ran[0] != "agent send hub -- "+nudge {
		t.Errorf("ran %q", h.ran)
	}
}

// Going into a session hands this terminal over, and the screen is the same
// agent's when the person comes back. One with a window of its own says where
// it is. One skein can't take them
// to runs nothing and says the command, and so does a visit that failed.
//
// What it costs when this fails: a person comes back from an agent to another
// screen, or presses ↵ and nothing says why nothing happened.
func TestAPersonGoesIntoTheSessionAndBack(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		set   func(*AgentRead)
		fails error
		went  bool
		says  string
	}{
		{name: "tmux", went: true},
		{name: "Superset", set: func(r *AgentRead) { r.In, r.Back = "Superset", "" }, went: true, says: "hub is open in its own window."},
		{name: "no way", set: func(r *AgentRead) { r.NoWay = "it runs on another machine" }, says: "it runs on another machine. In another terminal, run skein agent attach hub."},
		{name: "it fails", fails: errors.New("no server running"), went: true, says: "skein couldn't take you into hub's session. In another terminal, run skein agent attach hub."},
	} {
		h := &visitingHand{fails: c.fails}
		m := agentModel(t, hubAt(WaitDialog, c.set), h)
		m.takes = func(v tea.ExecCommand, back tea.ExecCallback) tea.Cmd {
			return func() tea.Msg { return back(v.Run()) }
		}
		if cmd := pressed(m); c.went {
			ends(t, m, cmd)
		} else if cmd != nil {
			t.Errorf("%s: something was asked for", c.name)
		}
		if (len(h.went) == 1 && h.went[0] == "acme/hub") != c.went || m.Screen() != ScreenAgent || m.one.name != "hub" || len(h.ran) != 0 {
			t.Errorf("%s: went to %q, ran %q, on %v", c.name, h.went, h.ran, m.Screen())
		}
		has(t, strings.Join(strings.Fields(strings.ReplaceAll(m.View(), "│", "")), " "), c.says)
	}
}

// A pause and a stop run the command a person types and say how it ended, a
// refusal in the command's own words, on the agent's screen or on the one the
// person left it for. A second act waits for the first.
//
// What it costs when this fails: a person who went on to another screen never
// learns that the agent was not stopped.
func TestAnActSaysHowItEndedWhereverThePersonIs(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "1 agent paused"}, {Says: "it has unsaved work"}, {Unsure: true, Says: "it was ended"}}}
	m := agentModel(t, hubAt(WaitPrompt, nil), h)
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "down", "down", "down")
	has(t, m.View(), "$ skein agent pause hub")
	cmd := pressed(m)
	has(t, m.View(), "Pausing hub…")
	if again := pressed(m); again != nil {
		t.Error("a second act runs beside the first")
	}
	ends(t, m, cmd)
	has(t, m.View(), "hub is paused. Its files and conversation are kept.")
	uitest.Run(s, 80, 24, "down")
	cmd = pressed(m)
	uitest.Run(s, 80, 24, "esc", "esc")
	if m.Screen() != ScreenFleet {
		t.Fatalf("esc twice goes to %v", m.Screen())
	}
	has(t, m.View(), "Stopping hub…")
	ends(t, m, cmd)
	has(t, m.View(), "hub wasn't stopped: it has unsaved work")
	uitest.Run(s, 80, 24, "esc")
	if strings.Contains(m.View(), "unsaved") {
		t.Errorf("a stop said once is said again:\n%s", m.View())
	}
	if want := []string{"agent pause hub", "agent stop hub"}; !slices.Equal(h.ran, want) {
		t.Errorf("ran %q, want %q", h.ran, want)
	}
	m.didDeed(deedMsg{deed: deed{fleet: "acme", name: "hub", act: actStop}, did: h.dids[0]})
	has(t, m.View(), "acme: skein can't tell yet whether hub stopped: it was ended")
}

// Its log is the last lines that fit, the newest last, or why it was not
// read, and esc goes back to the agent, then to the agents.
//
// What it costs when this fails: the lines a person opened the log for are
// the ones cut off.
func TestAnAgentsLogEndsOnItsNewestLine(t *testing.T) {
	t.Parallel()
	m := agentModel(t, hubAt(WaitNone, nil), &recordingHand{})
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "down")
	pressed(m)
	has(t, m.View(), "hub › Its log", "reading…")
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "10:0" + string(rune('a'+i)) + " Bash"
	}
	m.Update(agentLogMsg{fleet: "acme", name: "hub", log: AgentLog{Read: true, Lines: lines}})
	if f := m.View(); !strings.Contains(f, "10:0t Bash") || strings.Contains(f, "10:0a Bash") {
		t.Errorf("20 lines on 19 rows leave the newest out:\n%s", f)
	}
	m.Update(agentLogMsg{fleet: "acme", name: "hub", log: AgentLog{Why: "its transcript can't be read"}})
	has(t, m.View(), "Couldn't read its log: its transcript can't be read")
	uitest.Run(s, 80, 24, "esc")
	if m.Screen() != ScreenAgent || m.one.logs {
		t.Errorf("esc on the log goes to %v", m.Screen())
	}
	uitest.Run(s, 80, 24, "esc")
	if on, _ := m.onAgent(); m.Screen() != ScreenAgents || on.Name != "hub" {
		t.Errorf("esc on hub goes to %v, on %q", m.Screen(), on.Name)
	}
}

// With no hand, as under --dry-run, an agent's screen shows the command and ↵
// runs nothing; a hand that takes nobody into a session offers no key for it.
//
// What it costs when this fails: a dry run sends a note, or a key does nothing.
func TestAnAgentsScreenWithNoHandRunsNothing(t *testing.T) {
	t.Parallel()
	m := agentModel(t, hubAt(WaitPrompt, nil), nil)
	if cmd := pressed(m); cmd != nil || m.one.typing || strings.Contains(m.View(), "↵  reply") {
		t.Errorf("with no hand ↵ replies:\n%s", m.View())
	}
	has(t, m.View(), "$ skein agent send hub")
	m = agentModel(t, hubAt(WaitDialog, nil), &recordingHand{})
	if cmd := pressed(m); cmd != nil || strings.Contains(m.View(), "↵  answer") {
		t.Errorf("a hand that takes nobody in is asked to:\n%s", m.View())
	}
	has(t, m.View(), "$ skein agent attach hub")
}
