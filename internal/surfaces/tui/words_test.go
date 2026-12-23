package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// acmeAlone is acme, open on its overview, as set leaves it, acting through h.
func acmeAlone(t *testing.T, h Hand, set func(*Fleet)) (*Model, func(func(*Fleet))) {
	t.Helper()
	f := Fleet{Name: "acme", Here: true, Read: true, Agents: 3, Keeps: KeepsYes}
	set(&f)
	world := func() World { return World{Counted: true, Engine: EngineUp, Fleets: []Fleet{f}} }
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return world() }).Showing(world())
	if h != nil {
		m.Acting(h)
	}
	m.width, m.height = 80, 24
	m.openFleet("acme")
	return m, func(set func(*Fleet)) {
		set(&f)
		m.see(world())
	}
}

// flat is m's screen in one line, so where a sentence wraps is no matter.
func flat(m *Model) string { return inLine(m.View()) }

// inLine is frame, with no colour in it, so.
func inLine(frame string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(frame, "│", " ")), " ")
}

// A fleet skein stopped starting says so with nothing queued too, and one
// whose loop fails while its start runs says that, not only how long it takes.
// A count of failures from before the start is not the start's.
//
// What it costs when this fails: a stopped fleet looks healthy until something
// is queued, or a person watches a start count seconds that can't end.
func TestAFailingLoopIsSaidWithNothingQueuedAndWhileItStarts(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "the Engine is up again"}}}
	m, set := acmeAlone(t, h, func(f *Fleet) { f.Off, f.Keeps, f.Ends = 3, KeepsStopped, 5 })
	has(t, flat(m), "No agent will start by itself: acme's queue stopped, after its agents ended 5 times. This computer › Engine says why.", "▌› Start acme")
	if m.startEngine() == nil {
		t.Fatal("the row starts nothing")
	}
	if set(func(*Fleet) {}); strings.Contains(flat(m), "loop failed") {
		t.Errorf("a failure from before the start is said as the start's:\n%s", m.View())
	}
	set(func(f *Fleet) { f.Keeps, f.Ends = KeepsYes, 0 })
	if strings.Contains(flat(m), "loop failed") {
		t.Errorf("a loop that has not failed is said to:\n%s", m.View())
	}
	set(func(f *Fleet) { f.Ends = 1 })
	has(t, m.View(), "Starting acme…", "acme's loop failed once. Its Engine log says why.")
}

// A queued agent behind a lead a person put away is said to wait for that
// lead, with what to do, and never to start by itself.
//
// What it costs when this fails: the app says there is nothing to do while an
// agent waits for a lead only a person starts.
func TestAQueuedAgentSaysWhichLeadToStart(t *testing.T) {
	t.Parallel()
	m, set := acmeAlone(t, nil, func(f *Fleet) {
		f.Running, f.Queued, f.Off, f.Waits = 1, 1, 1, []LeadOff{{Lead: "lead", How: "paused", N: 1}}
	})
	has(t, m.View(), "1 queued agent waits for lead, which is paused: start lead.", "Not running 2 …   1 queued · 1 off")
	set(func(f *Fleet) { f.Queued, f.Keeps = 2, KeepsUnread })
	has(t, flat(m), "waits for lead, which is paused: start lead.", "Whether skein starts the queued agents by itself is unread.")
}

// Start on an agent's own screen starts that agent, with no list between, and
// esc goes back to it. A start that failed is not said once the agent runs.
//
// What it costs when this fails: a person picks the agent they had open a
// second time, or reads that nothing was done beside the agent running.
func TestStartOnAnAgentsScreenStartsThatAgent(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: Hold{Starts: true}, dids: []Did{{Says: "nothing was done"}}}
	m := agentModel(t, hubAt(WaitUnread, func(r *AgentRead) { r.Status = StatusOff }), h)
	asked := pressed(m)
	if m.Screen() != ScreenStarting || m.run.agent != "hub" || asked == nil {
		t.Fatalf("↵ on hub's start opens %v for %q", m.Screen(), m.run.agent)
	}
	m.Update(answered(m.Update(asked())))
	if !slices.Equal(h.ran, []string{"agent start hub"}) {
		t.Errorf("it ran %q", h.ran)
	}
	has(t, flat(m), "hub didn't start: nothing was done")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.Screen() != ScreenAgent || m.one.name != "hub" {
		t.Fatalf("esc on the start opens %v on %q", m.Screen(), m.one.name)
	}
	has(t, flat(m), "hub didn't start: nothing was done")
	w := m.world
	w.Fleets = slices.Clone(w.Fleets)
	for i := range w.Fleets {
		if w.Fleets[i].Name == "acme" {
			w.Fleets[i].Runs = append(slices.Clone(w.Fleets[i].Runs), AtWork{Agent: "hub", State: "idle"})
		}
	}
	m.see(w)
	if f := flat(m); strings.Contains(f, "nothing was done") || !strings.Contains(f, "hub is running.") {
		t.Errorf("hub runs, and its failed start is still said:\n%s", f)
	}
}

// An act takes the words of the one before it off the screen, and a fleet's
// start that failed is not said once the fleet runs.
//
// What it costs when this fails: an old line stands above a newer one that
// denies it, and a person can't tell which is so.
func TestAnActDropsTheWordsOfTheOneBefore(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: Hold{Starts: true}, dids: []Did{{Says: "no answer in 10 s"}}}
	m, set := acmeAlone(t, h, func(f *Fleet) { f.Off = 3 })
	m.Update(answered(m.startEngine()))
	set(func(*Fleet) {})
	has(t, flat(m), "acme didn't start: no answer in 10 s")
	set(func(f *Fleet) { f.Running, f.Off = 3, 0 })
	if strings.Contains(flat(m), "didn't start") {
		t.Errorf("acme runs, and is said not to have started:\n%s", m.View())
	}
	m.engine.told = "Skein starts them as room frees."
	m.one.name = "hub"
	m.doTo(actStop, "Stopping hub…", nil)
	if m.engine.told != "" {
		t.Errorf("a stop leaves %q on the screen", m.engine.told)
	}
}

// A start that says who is paused is not followed by the row saying it again,
// and a command that opens a sentence keeps its small letter.
//
// What it costs when this fails: the panel repeats itself, or shows a command
// that can't be typed as it is written.
func TestAStartsWordsAreSaidOnceAndAsTyped(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "nothing was started: 3 agents are paused; " + strings.TrimSuffix(startsOne, ".")}}}
	m, set := acmeAlone(t, h, func(f *Fleet) { f.Off, f.OnlyPaused = 3, 3 })
	m.Update(answered(m.startEngine()))
	set(func(*Fleet) {})
	if f := flat(m); strings.Count(f, "3 agents are paused") != 1 || !strings.Contains(f, "Start acme, which starts no paused agent") {
		t.Errorf("who is paused is not said once:\n%s", f)
	}
	for says, want := range map[string]string{
		"skein agent shows them": "skein agent shows them.",
		"the Engine is up.":      "The Engine is up.",
		"skeins are wound":       "Skeins are wound.",
	} {
		if got := sentence(says); got != want {
			t.Errorf("%q is said as %q, not %q", says, got, want)
		}
	}
}

// An agent paused for another's start says so on its own screen.
//
// What it costs when this fails: a person watching an agent sees it go off,
// and never why.
func TestAnAgentPausedForRoomSaysForWhom(t *testing.T) {
	t.Parallel()
	m := agentModel(t, hubAt(WaitUnread, func(r *AgentRead) { r.Status, r.RoomFor = StatusOff, "builder" }), nil)
	has(t, flat(m), "Paused to make room for builder.")
}
