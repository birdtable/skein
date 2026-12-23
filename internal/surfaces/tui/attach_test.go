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

// ↵ on a need of Fleets goes straight to its agent's screen, whatever the need
// is, with the command that shows the agent beside the keys, and esc comes back
// to it. On an overview a question still goes into the session, and a stalled
// agent opens its screen, where it is nudged. A need of nobody the fleet
// declares opens the fleet on it, as it did.
//
// What it costs when this fails: a person who picks the agent that waits on
// them has to find it again on the next screen.
func TestANeedOpensItsAgentsScreen(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	w.Fleets[1].Names, w.Fleets[2].Names = []string{"hub", "builder-2"}, []string{"lead"}
	for i := range w.Needs {
		w.Needs[i].Verb = VerbAnswer
		if w.Needs[i].Agent == "builder-2" {
			w.Needs[i].Verb = VerbOpen
		}
	}
	h := &enteringHand{}
	m := fleetsModel(w).Reading(t.Context(), nil).Opening(&oneAgent{}).Acting(h)
	s := uitest.ModelScreen(m)
	uitest.Run(s, 100, 24, "down")
	has(t, m.View(), "▌› shop/lead", "$ skein agent show lead --fleet shop")
	if cmd := pressed(m); m.Screen() != ScreenAgent || m.Fleet() != "shop" || m.one.name != "lead" || cmd == nil || len(h.entered) != 0 {
		t.Fatalf("↵ on shop/lead's need opens %v on %q of %q", m.Screen(), m.one.name, m.Fleet())
	}
	uitest.Run(s, 100, 24, "esc")
	if m.Screen() != ScreenFleets || !strings.Contains(m.View(), "▌› shop/lead") {
		t.Errorf("esc is not back on the need:\n%s", m.View())
	}

	m.openFleet("acme")
	m.actOnNeed(w.needsOf("acme")[1].key())
	has(t, m.View(), "▌› builder-2", "↵  open", "skein agent show builder-2")
	pressed(m)
	if m.Screen() != ScreenAgent || m.one.name != "builder-2" || len(h.entered) != 0 {
		t.Errorf("↵ on a stalled agent opens %v on %q and enters %q", m.Screen(), m.one.name, h.entered)
	}
	uitest.Run(s, 100, 24, "esc", "up")
	has(t, m.View(), "▌› hub", "↵  answer", "skein agent attach hub")
	pressed(m)
	if m.Screen() != ScreenFleet || !slices.Equal(h.entered, []string{"acme/hub"}) {
		t.Errorf("↵ on a question opens %v and enters %q", m.Screen(), h.entered)
	}

	w.Fleets[2].Names = nil
	m = fleetsModel(w).Reading(t.Context(), nil).Opening(&oneAgent{}).Acting(h)
	uitest.Run(uitest.ModelScreen(m), 100, 24, "down", "enter")
	if m.Screen() != ScreenFleet || m.Fleet() != "shop" {
		t.Errorf("a need of nobody shop declares opens %v of %q", m.Screen(), m.Fleet())
	}
}
