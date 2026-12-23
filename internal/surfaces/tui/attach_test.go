package tui

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"
)

// enteringHand is a recordingHand that can take a person into a session.
type enteringHand struct {
	recordingHand
	entered []string
}

func (h *enteringHand) Enter(_ context.Context, fleet, agent string) tea.ExecCommand {
	h.entered = append(h.entered, fleet+"/"+agent)
	return noExec{}
}

type noExec struct{}

func (noExec) Run() error          { return nil }
func (noExec) SetStdin(io.Reader)  {}
func (noExec) SetStdout(io.Writer) {}
func (noExec) SetStderr(io.Writer) {}

// On a needs-you row of the overview the key bar names what ↵ does and the
// command it is, and ↵ does it: answer or talk goes into
// the agent's session, a held start opens Start on the agent.
//
// What it costs when this fails: the row says an agent needs you and no key on
// it does anything.
func TestANeedRowNamesItsVerbAndDoesIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		verb, bar, typed string
		entered          []string
	}{
		{VerbAnswer, "↵  answer", "skein agent attach hub --fleet shop", []string{"shop/hub"}},
		{VerbTalk, "↵  talk", "skein agent attach hub --fleet shop", []string{"shop/hub"}},
		{VerbStart, "↵  start …", "skein fleet show --fleet shop", nil},
		{"", "", "skein fleet show --fleet shop", nil},
	} {
		w := threeNeeds()
		w.Needs = []Need{{Fleet: "shop", Agent: "hub", Reason: "waiting", Verb: c.verb}}
		h := &enteringHand{}
		m := handModel(h).Showing(w)
		uitest.Run(uitest.ModelScreen(m), 100, 24)
		m.openFleet("shop")
		m.actOnNeed(w.Needs[0].key())
		frame := m.View()
		if c.bar != "" && !strings.Contains(frame, c.bar) || c.bar == "" && strings.Contains(frame, "↵") {
			t.Errorf("verb %q: the key bar does not name %q:\n%s", c.verb, c.bar, frame)
		}
		if !strings.Contains(frame, c.typed) {
			t.Errorf("verb %q: the frame has no %q:\n%s", c.verb, c.typed, frame)
		}
		pressed(m)
		if !slices.Equal(h.entered, c.entered) {
			t.Errorf("verb %q: entered %v, want %v", c.verb, h.entered, c.entered)
		}
		if c.verb == VerbStart && m.Screen() != ScreenStart {
			t.Errorf("↵ on a held start stayed on screen %d", m.Screen())
		}
	}
}

// An app that can't take a person anywhere, in an agent's session or under
// --dry-run, offers no answer key and still shows the command.
func TestANeedRowWithNoHandShowsTheCommandOnly(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	w.Needs = []Need{{Fleet: "acme", Agent: "hub", Reason: "waiting", Verb: VerbAnswer}}
	m := handModel(nil).Showing(w)
	uitest.Run(uitest.ModelScreen(m), 100, 24)
	m.openFleet("acme")
	m.actOnNeed(w.Needs[0].key())
	frame := m.View()
	if strings.Contains(frame, "↵") || !strings.Contains(frame, "skein agent attach hub") {
		t.Errorf("an app with no hand:\n%s", frame)
	}
}

// A stalled agent's row opens its screen, where it can be nudged or paused,
// and ↵ on any agent's need of Fleets goes straight there, esc back to Fleets.
//
// What it costs when this fails: a person is taken into a session that hangs,
// or stops a screen short of the agent they picked.
func TestANeedOpensItsAgentsScreen(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	w.Needs = []Need{{Fleet: "shop", Agent: "hub", Reason: "stalled", Verb: VerbOpen}}
	m := handModel(&enteringHand{}).Opening(&oneAgent{}).Showing(w)
	uitest.Run(uitest.ModelScreen(m), 100, 24)
	m.openFleet("shop")
	m.actOnNeed(w.Needs[0].key())
	if frame := m.View(); !strings.Contains(frame, "↵  open") {
		t.Errorf("the key bar does not name open:\n%s", frame)
	}
	pressed(m)
	if m.Screen() != ScreenAgent {
		t.Errorf("↵ on a stalled agent is on screen %d, not the agent's", m.Screen())
	}

	w.Needs[0].Verb = VerbAnswer
	m = fleetsModel(w).Opening(&oneAgent{}).Acting(&enteringHand{})
	s := uitest.ModelScreen(m)
	uitest.Run(s, 100, 24, "enter")
	if m.Screen() != ScreenAgent {
		t.Errorf("↵ on a need of Fleets is on screen %d, not the agent's", m.Screen())
	}
	uitest.Run(s, 100, 24, "esc")
	if m.Screen() != ScreenFleets {
		t.Errorf("esc from it is on screen %d, not Fleets", m.Screen())
	}
}
