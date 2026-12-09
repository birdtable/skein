package hooks_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/standdown"
)

// steps is one session's hook, its binding held in memory and every event
// it spools kept.
type steps struct {
	dirs    paths.Dirs // the run\'s folders, where a Stop reads the stand-down request
	t       *testing.T
	binding state.Binding
	readErr error
	bindErr error
	events  []event.Event
	tries   int // reads and writes of the binding
}

func newSteps(t *testing.T) *steps {
	t.Helper()
	return &steps{t: t, dirs: paths.Dirs{State: t.TempDir()}, binding: state.Binding{Project: "acme", Agent: "builder-2", SessionID: "s1"}}
}

// run runs native as the binary's hook does and returns the exit code and
// the step id the event was spooled with.
func (s *steps) run(native, session string) (int, string) {
	s.t.Helper()
	active := strings.HasSuffix(native, "+active") // a Stop while it goes on for a stop hook
	native = strings.TrimSuffix(native, "+active")
	payload := `{"hook_event_name":"` + native + `","session_id":"` + session + `","cwd":"/w","tool_name":"Read","tool_use_id":"t1","stop_hook_active":` +
		strconv.FormatBool(active) + `}`
	before := len(s.events)
	d := hook.Deps{Read: claude.ReadEvent, Encode: claude.Encode, EncodeDeny: claude.EncodeDeny, Says: &claude.Claude{},
		In: strings.NewReader(payload), Out: &strings.Builder{}, Err: &strings.Builder{}, Deps: hooks.Deps{
			Env:    hooks.Env{Project: "acme", Agent: "builder-2"},
			Dirs:   s.dirs,
			Record: func(_ paths.Dirs, e event.Event) error { s.events = append(s.events, e); return nil },
			Bound: func(paths.Dirs, string, string) (state.Binding, error) {
				s.tries++
				if s.readErr != nil {
					return state.Binding{}, s.readErr
				}
				return s.binding, nil
			},
			Bind: func(_ paths.Dirs, b state.Binding) error {
				s.tries++
				if s.bindErr != nil {
					return s.bindErr
				}
				s.binding = b
				return nil
			},
		}}
	code := hook.Run(hook.Runtime, native, "", d)
	// one line per event, and for a Stop the hook blocks for a stand-down
	// the telling's guard.decision beside it, under the same step
	added := s.events[before:]
	if len(added) == 0 || len(added) > 2 {
		s.t.Fatalf("%s spooled %d events, want 1", native, len(added))
	}
	if len(added) == 2 && (added[1].Kind != event.GuardDecision || added[1].Data["guard"] != "standdown" || added[1].Step != added[0].Step) {
		s.t.Fatalf("%s spooled a second line %s %v at step %q, want only a stand-down's telling at %q", native, added[1].Kind, added[1].Data, added[1].Step, added[0].Step)
	}
	return code, added[len(added)-1].Step
}

// Every event between a prompt and its Stop carries the step the prompt
// minted, the Stop included, whether its line is the event's own or one an
// entry adds (a PreToolUse's tool.before); the next prompt mints the next,
// and an event between two turns, or a session's start or end, carries
// none. A Stop the hook blocks for a stand-down goes on with the same turn
// to the Stop that follows.
//
// What it costs when this fails: the index cannot put a tool call, a
// guard's decision or a cost line under the turn that caused it, and every
// rollup by step counts each event as a turn of its own.
func TestStepIDsFollowTurns(t *testing.T) {
	s := newSteps(t)
	turn := []struct{ event, want string }{
		{hook.EvUserPromptSubmit, "s1:1"},
		{hook.EvPreToolUse, "s1:1"},
		{hook.EvPostToolUse, "s1:1"},
		{hook.EvNotification, "s1:1"},
		{hook.EvPostToolUse, "s1:1"},
		{hook.EvStop, "s1:1"},
		{hook.EvNotification, ""},
		{hook.EvUserPromptSubmit, "s1:2"},
		{hook.EvPostToolUseFailure, "s1:2"},
		{hook.EvStopFailure, "s1:2"},
		{hook.EvPostToolUse, ""},
		{hook.EvUserPromptSubmit, "s1:3"},
		{hook.EvSessionEnd, ""},
		{hook.EvStop, "s1:3"},
		{hook.EvUserPromptSubmit, "s1:4"},
		{"ask a stand-down", ""},
		{hook.EvStop, "s1:4"},
		{hook.EvPreToolUse, "s1:4"},
		{hook.EvStop + "+active", "s1:4"},
		{hook.EvNotification, ""},
	}
	for i, e := range turn {
		if e.event == "ask a stand-down" {
			if _, err := standdown.Ask(s.dirs, "acme", "builder-2", "s1", "operator", time.Date(2026, 11, 4, 3, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if code, got := s.run(e.event, "s1"); code != 0 || got != e.want {
			t.Errorf("event %d, %s: exit %d, step %q, want %q", i, e.event, code, got, e.want)
		}
	}
	if s.binding.Step != 4 || s.binding.InTurn {
		t.Errorf("the binding holds step %d, in a turn %v; want 4 and none open", s.binding.Step, s.binding.InTurn)
	}
	if _, got := s.run(hook.EvUserPromptSubmit, "s2"); got != "" {
		t.Errorf("a session the binding does not name was stamped %q from its counter", got)
	}
	if id, _ := hooks.Stamp(state.Binding{SessionID: "s1", Step: 7}, "s1", hooks.Opens); id != "s1:8" {
		t.Errorf("a resumed session's next step is %q, want s1:8", id)
	}
}

// A binding that cannot be read, or a counter that cannot be written,
// stamps no step: the event is spooled all the same, nothing is said, and
// the hook exits 0 inside the budget the plugin gives a recording entry,
// since it tries the binding once, a read and at most one write, and
// never waits on it again.
//
// What it costs when this fails: a full disk or a binding mid-rewrite
// drops the session's events, or blocks every prompt it is sent.
func TestStepStampFailsOpen(t *testing.T) {
	cases := []struct {
		name  string
		fail  func(s *steps)
		event string
	}{
		{"an unreadable binding, at a prompt", func(s *steps) { s.readErr = errors.New("binding.json: unexpected end of JSON input") }, hook.EvUserPromptSubmit},
		{"an unreadable binding, mid turn", func(s *steps) { s.readErr = errors.New("binding.json: permission denied") }, hook.EvPostToolUse},
		{"an unreadable binding, at a stop", func(s *steps) { s.readErr = errors.New("binding.json: permission denied") }, hook.EvStop},
		{"a counter that cannot be written", func(s *steps) { s.bindErr = errors.New("no space left on device") }, hook.EvUserPromptSubmit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSteps(t)
			s.binding.InTurn, s.binding.Step = true, 4
			c.fail(s)
			code, got := s.run(c.event, "s1")
			if code != 0 || got != "" || s.tries > 2 {
				t.Errorf("exit %d, step %q, the binding tried %d times; want exit 0, no step, at most a read and a write", code, got, s.tries)
			}
		})
	}
}

// A session resumed under the same id, as after a park, goes on from the
// count its binding held, with no turn open; a new session counts from none.
//
// What it costs when this fails: a resumed session mints s1:1 again, and
// two turns share one step id.
func TestAResumedSessionGoesOnCounting(t *testing.T) {
	for _, c := range []struct {
		session string
		want    int
	}{{"s1", 4}, {"s2", 0}} {
		var wrote []state.Binding
		d := hook.Deps{Read: claude.ReadEvent, Encode: claude.Encode, Out: &strings.Builder{}, Err: &strings.Builder{},
			In: strings.NewReader(`{"hook_event_name":"SessionStart","session_id":"` + c.session + `","source":"resume","cwd":"/w"}`),
			Deps: hooks.Deps{
				Env:    hooks.Env{Project: "acme", Agent: "builder-2"},
				Load:   func(string) (*hooks.Project, error) { return nil, errors.New("no roster in this test") },
				Record: func(paths.Dirs, event.Event) error { return nil },
				Bound: func(paths.Dirs, string, string) (state.Binding, error) {
					return state.Binding{Project: "acme", Agent: "builder-2", SessionID: "s1", Step: 4, InTurn: true}, nil
				},
				Bind: func(_ paths.Dirs, b state.Binding) error { wrote = append(wrote, b); return nil },
			}}
		if code := hook.Run(hook.Runtime, hook.EvSessionStart, "", d); code != 0 || len(wrote) != 1 {
			t.Fatalf("%s: exit %d, %d bindings written", c.session, code, len(wrote))
		}
		if wrote[0].Step != c.want || wrote[0].InTurn {
			t.Errorf("%s: the new binding holds step %d, in a turn %v; want %d and none open", c.session, wrote[0].Step, wrote[0].InTurn, c.want)
		}
	}
}
