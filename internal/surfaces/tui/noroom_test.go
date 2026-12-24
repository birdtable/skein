package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// recordingHand is a Hand that runs nothing: it answers each start's reading
// with hold and each command with the next of dids, and keeps what was run.
type recordingHand struct {
	hold Hold
	dids []Did
	ran  []string
	up   bool // the Engine is up once it ran its commands
	can  Pausable
}

func (h *recordingHand) Pausable(context.Context, int) Pausable { return h.can }

func (h *recordingHand) Hold(_ context.Context, _, agent string) Hold {
	out := h.hold
	out.Agent = agent
	return out
}

func (h *recordingHand) Run(_ context.Context, args []string) Did {
	h.ran = append(h.ran, strings.Join(args, " "))
	d := h.dids[0]
	h.dids = h.dids[1:]
	return d
}

// fullCap is a start acme's cap holds, two agents idle for it.
func fullCap() Hold {
	now := *at(0)
	since := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	return Hold{
		Queues: true, At: now,
		Limits: []Limit{{Guard: spec.GuardCap, Of: "acme", Used: 6, Max: 6, Full: true}, {Guard: spec.GuardMachine, Used: 9, Max: 20}},
		Idle:   []Idle{{Name: "tester", Since: since(130 * time.Minute)}, {Name: "scribe", Since: since(14 * time.Minute)}},
	}
}

// handModel is the app on acme's Start screen, acting through h.
func handModel(h Hand) *Model {
	m, _ := startModel(acmeRoster())
	m.Acting(h)
	uitest.Run(uitest.ModelScreen(m), 80, 24, "enter")
	return m
}

// pressed is what a press of ↵ asks for, not yet answered.
func pressed(m *Model) tea.Cmd { return m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) }

// With the fleet at its cap, ↵ on an agent starts nothing: the panel names
// the full limit and its count, this computer's beside it, says what a pause
// is, and offers one row for each idle agent, longest idle first, then the
// queue. The key bar has the command the row runs first.
//
// What it costs when this fails: a person told only "no room" can't tell
// their fleet's cap from the computer's, or ↵ runs a command they never saw.
func TestNoRoomNamesTheFullLimitAndOffersAPause(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: fullCap()}
	m := handModel(h)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame
	uitest.Golden(t, "noroom-80", f)
	if len(h.ran) != 0 {
		t.Fatalf("↵ on an agent with no room ran %q", h.ran)
	}
	for _, want := range []string{
		"╭─ api-fixer-2 ─", "─ no room ─",
		"api-fixer-2 can't start yet. acme's share of this computer is 6 agents,", "(This computer runs 20 at most.)",
		"▌› Pause tester and start api-fixer-2    tester is idle 2 h", "Pause scribe and start api-fixer-2    scribe is idle 14 min",
		"Pausing closes an agent; its work and conversation are kept.", "Queue it",
		"$ skein agent pause tester",
	} {
		if !strings.Contains(f, want) {
			t.Errorf("the panel lacks %q:\n%s", want, f)
		}
	}
}

// ↵ on a pause row runs that agent's pause, then the start, and nothing
// else. A pause that is refused starts and queues nothing, and esc offers the
// rows again.
//
// What it costs when this fails: a start is queued behind an agent that kept
// its place, or an agent nobody chose is paused.
func TestAPauseComesBeforeTheStartOrNothingDoes(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: fullCap(), dids: []Did{{OK: true}, {OK: true}}}
	m := handModel(h)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter", "down", "enter").Frame
	if want := []string{"agent pause scribe", "agent start api-fixer-2"}; !slices.Equal(h.ran, want) {
		t.Errorf("↵ on scribe's row ran %q, not %q", h.ran, want)
	}
	if !strings.Contains(f, "✓ Paused scribe. Its work and conversation are kept.") || !strings.Contains(f, "◐ Starting api-fixer-2.") {
		t.Errorf("the panel does not say how each step ended, or says an agent whose session was not read runs:\n%s", f)
	}

	h = &recordingHand{hold: fullCap(), dids: []Did{{Says: "tester is left running: it is working"}}}
	m = handModel(h)
	s := uitest.ModelScreen(m)
	f = uitest.Run(s, 80, 24, "enter", "enter").Frame
	if !slices.Equal(h.ran, []string{"agent pause tester"}) {
		t.Errorf("after a refused pause the app ran %q", h.ran)
	}
	if !strings.Contains(f, "tester wasn't paused: tester is left running: it is working") || !strings.Contains(f, "api-fixer-2 wasn't started, and it isn't queued.") {
		t.Errorf("a refused pause is not said:\n%s", f)
	}
	h = &recordingHand{hold: fullCap(), dids: []Did{{Unsure: true, Says: "skein agent pause did not finish"}}}
	cut := uitest.Run(uitest.ModelScreen(handModel(h)), 80, 24, "enter", "enter").Frame
	if len(h.ran) != 1 || !strings.Contains(cut, "can't tell yet whether tester is paused") || strings.Contains(cut, "wasn't paused") {
		t.Errorf("a pause that was cut off reads as none, or the start went on (%q):\n%s", h.ran, cut)
	}
	if f = uitest.Run(s, 80, 24, "esc").Frame; !strings.Contains(f, "Pause tester and start api-fixer-2") {
		t.Errorf("esc after a refused pause does not offer the rows again:\n%s", f)
	}
}

// The last row queues the start by the start alone, and its own words say so.
// With nobody idle it is the one row, and the panel says why there is no
// other.
//
// What it costs when this fails: a queued start reads as a failed one, and is
// asked for again.
func TestQueueRunsTheStartAlone(t *testing.T) {
	t.Parallel()
	hold := fullCap()
	hold.Idle = nil
	h := &recordingHand{hold: hold, dids: []Did{{Queued: true, Says: "api-fixer-2 is queued 1st: cap 6 reached (6 running)"}}}
	m := handModel(h)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "enter").Frame
	if !strings.Contains(f, "Nobody in acme is idle, so nobody can be paused.") || !strings.Contains(f, "▌› Queue it") {
		t.Errorf("with nobody idle the queue is not the one row:\n%s", f)
	}
	f = uitest.Run(s, 80, 24, "enter").Frame
	if !slices.Equal(h.ran, []string{"agent start api-fixer-2"}) || !strings.Contains(f, "api-fixer-2 is queued 1st") || strings.Contains(f, "didn't start") {
		t.Errorf("the queue ran %q and says:\n%s", h.ran, f)
	}
}

// With room ↵ starts the agent, and the panel says it runs only once its
// session is read, with who starts after it.
//
// What it costs when this fails: a session that died on its way up reads as
// one at work.
func TestAStartWithRoomIsRunningOnlyOnceItsSessionIsRead(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: Hold{Starts: true, Resumes: true}, dids: []Did{{OK: true}}}
	m := handModel(h)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "w", "e", "b", "-", "l", "enter").Frame
	if !slices.Equal(h.ran, []string{"agent start web-lead"}) || !strings.Contains(f, "◐ Starting web-lead, with its last conversation.") {
		t.Fatalf("↵ with room ran %q and says:\n%s", h.ran, f)
	}
	if !strings.Contains(f, "web-builder-1 and") {
		t.Errorf("who waits for the lead is not named:\n%s", f)
	}
	r := acmeRoster()
	r.Members[3].Status = StatusRunning
	m.Update(rosterMsg{roster: r})
	if f = uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "✓ Started web-lead, with its last conversation.") {
		t.Errorf("a read session is not said to run:\n%s", f)
	}
}

// esc while the room is read calls the start off, an unread reading starts
// nothing (R4), and ↵ while a command runs does nothing more.
//
// What it costs when this fails: an agent starts after the person left the
// screen, or one press too many starts it twice.
func TestNothingStartsAfterEscOrUnreadOrTwice(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: Hold{Starts: true}, dids: []Did{{OK: true}}}
	m := handModel(h)
	reading := pressed(m)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd := m.Update(reading()); cmd != nil || m.Screen() != ScreenStart || len(h.ran) != 0 {
		t.Errorf("a reading that came back after esc went on (screen %d, ran %q)", m.Screen(), h.ran)
	}

	run := m.Update(pressed(m)())
	if again := pressed(m); run == nil || again != nil {
		t.Errorf("↵ while the start runs asks for more, or the start was not asked for")
	}

	h = &recordingHand{hold: Hold{Unread: "claude's session list is unread"}}
	m = handModel(h)
	f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame
	if len(h.ran) != 0 || !strings.Contains(f, "claude's session list is unread") || !strings.Contains(f, "Try again") {
		t.Errorf("an unread reading ran %q and says:\n%s", h.ran, f)
	}
}

// A pause left while it runs goes on to its start, and wherever the person went
// says how both ended: on Fleets by the fleet's name, through a look at This
// computer, until they leave a screen that said it.
//
// What it costs when this fails: an agent is paused for a start that failed,
// and nobody is told.
func TestAStartLeftBehindSaysHowItEnded(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: fullCap(), dids: []Did{{OK: true}, {Says: "the disk is below its floor"}}}
	m := handModel(h)
	s := uitest.ModelScreen(m)
	m.Update(pressed(m)()) // the reading: no room
	pause := pressed(m)
	if f := uitest.Run(s, 80, 24, "esc", "esc", "esc").Frame; m.Screen() != ScreenFleets || !strings.Contains(f, "acme: ") {
		t.Fatalf("Fleets does not say what still runs in acme (screen %d):\n%s", m.Screen(), f)
	}
	uitest.Run(s, 80, 24, "m")
	start := m.Update(pause())
	if start == nil {
		t.Fatal("the pause that went through starts nothing")
	}
	m.Update(answered(start))
	f := uitest.Run(s, 80, 24, "esc").Frame
	for _, want := range []string{"Paused tester.", "api-fixer-2 didn't start: the disk is below"} {
		if !strings.Contains(strings.Join(strings.Fields(strings.ReplaceAll(f, "│", " ")), " "), want) {
			t.Errorf("Fleets lacks %q:\n%s", want, f)
		}
	}
	if f = uitest.Run(s, 80, 24, "enter").Frame; strings.Contains(f, "didn't start") {
		t.Errorf("an ending the person saw is said again:\n%s", f)
	}
}

// With no hand, an agent's session, the Start screen shows the command to
// type and ↵ runs nothing.
//
// What it costs when this fails: an agent starts another through a screen
// made for a person.
func TestWithNoHandTheAppShowsTheLineAndRunsNothing(t *testing.T) {
	t.Parallel()
	m := handModel(nil)
	if cmd := pressed(m); cmd != nil || m.Screen() != ScreenStart {
		t.Errorf("↵ with no hand acts (screen %d)", m.Screen())
	}
	if f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; !strings.Contains(f, "$ skein agent start api-fixer-2") || strings.Contains(f, "↵") {
		t.Errorf("with no hand the screen lacks the line to type, or offers ↵:\n%s", f)
	}
}

// Each limit is said in words with its counts, and one not read as unread,
// never 0 (R5).
//
// What it costs when this fails: a person pauses an agent of their fleet for
// a limit that is another's.
func TestEachLimitInWords(t *testing.T) {
	t.Parallel()
	for want, l := range map[string]Limit{
		"Team shop runs at most 3 agents at once, and 3 are running.":                          {Guard: spec.GuardShare, Of: "shop", Used: 3, Max: 3},
		"The fleet runs at most 2 of kind fixer at once, and 2 are running.":                   {Guard: spec.GuardKind, Of: "fixer", Used: 2, Max: 2},
		"This computer runs at most 20 agents at once, and 20 are running.":                    {Guard: spec.GuardMachine, Used: 20, Max: 20},
		"This computer keeps 2 of its 20 places for other fleets, and the other 18 are taken.": {Guard: spec.GuardMachine, Used: 18, Max: 20, Kept: 2},
		"acme's share of this computer is 1 agent, and 1 is running.":                          {Guard: spec.GuardCap, Of: "acme", Used: 1, Max: 1},
	} {
		if got := l.words(); got != want {
			t.Errorf("%+v says %q, not %q", l, got, want)
		}
	}
	if got := (Limit{Guard: spec.GuardCap, Of: "acme", Used: 2, Max: 6}).room(); got != "acme runs 6 at most." {
		t.Errorf("a cap with room says %q", got)
	}
	if got := (Limit{Guard: spec.GuardMachine, Unread: true}).room(); got != "This computer's count is unread." {
		t.Errorf("a count not read says %q", got)
	}
}
