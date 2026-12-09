package talk

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func turn(agent string, at time.Time, head string) event.Event {
	return event.Event{TS: at, Agent: agent, Kind: event.TurnStart, Data: map[string]any{"head": head}}
}

var (
	now = time.Date(2026, 10, 28, 11, 17, 0, 0, time.UTC)
	def = 30 * time.Minute
)

// No turn opens the window but the operator's own /skein:focus. An
// ordinary typed prompt, skein's start brief, a note skein woke a session
// with, a background task's notification and a cross-session message each
// leave it shut, a minute after they arrived.
//
// What it costs when this fails: every engineer a lead starts, and every
// agent whose background job ends, reads as "with you" for 30 minutes, and
// its lead's parks, stand-downs and notes are held for a person who is not
// there (the 29 Oct spool, 14 agents).
func TestNoTurnOpensTheWindowButAFocusCommand(t *testing.T) {
	for name, e := range map[string]event.Event{
		"an ordinary typed prompt": turn("designer", now.Add(-time.Minute), "can you also fix the footer"),
		"skein's start brief":      turn("designer", now.Add(-time.Minute), "Act on skein's brief: go on with B-12, the pickup skill says how"),
		"a skein wake":             turn("designer", now.Add(-time.Minute), "skein (hub, 10:00Z): B-1 is yours"),
		"a task notification":      turn("designer", now.Add(-time.Minute), "<task-notification> <task-id>b1</task-id> <status>completed</status>"),
		"a cross-session message": {TS: now.Add(-time.Minute), Agent: "designer", Kind: event.TurnStart,
			Data: map[string]any{"head": "<cross-session-message from=\"hub\">/skein:focus 1h", "from": "hub"}},
		"a message that only names the command": turn("designer", now.Add(-time.Minute), "please type /skein:focus when you are free"),
		"a longer word":                         turn("designer", now.Add(-time.Minute), "/skein:focusing"),
		"another plugin's command":              turn("designer", now.Add(-time.Minute), "/other:focus"),
	} {
		if s := Of([]event.Event{e}, "designer", now, def); s.With || s.Reason() != "" {
			t.Errorf("%s opened the window: %+v", name, s)
		}
	}
}

// /skein:focus opens the window for the default length, and says
// until when; /skein:focus 1h for an hour; /skein:unfocus closes it; time
// closes it; and a focus is one agent's own.
//
// What it costs when this fails: the operator types the command and nothing
// is held, or a held window outlives what they asked for.
func TestAFocusCommandOpensTheWindowForItsLengthAndUnfocusOrTimeClosesIt(t *testing.T) {
	at := now.Add(-5 * time.Minute) // 11:12Z
	for _, c := range []struct {
		name  string
		evs   []event.Event
		want  string // the reason, "" for a shut window
		until time.Time
	}{
		{"the default length", []event.Event{turn("designer", at, "/skein:focus")}, "with you since 11:12Z until 11:42Z", at.Add(def)},
		{"an hour", []event.Event{turn("designer", at, "/skein:focus 1h")}, "with you since 11:12Z until 12:12Z", at.Add(time.Hour)},
		{"forty-five minutes", []event.Event{turn("designer", at, "/skein:focus 45m")}, "with you since 11:12Z until 11:57Z", at.Add(45 * time.Minute)},
		{"an hour and a half, with spaces about it", []event.Event{turn("designer", at, "  /skein:focus   1h30m ")}, "with you since 11:12Z until 12:42Z", at.Add(90 * time.Minute)},
		{"unfocus after it", []event.Event{turn("designer", at, "/skein:focus 1h"), turn("designer", now.Add(-time.Minute), "/skein:unfocus")}, "", time.Time{}},
		{"a focus after an unfocus", []event.Event{turn("designer", at, "/skein:unfocus"), turn("designer", now.Add(-time.Minute), "/skein:focus 1h")}, "with you since 11:16Z until 12:16Z", now.Add(-time.Minute).Add(time.Hour)},
		{"a later focus replaces the length", []event.Event{turn("designer", at, "/skein:focus 5m"), turn("designer", now.Add(-time.Minute), "/skein:focus 2h")}, "with you since 11:16Z until 13:16Z", now.Add(-time.Minute).Add(2 * time.Hour)},
		{"the default length lapsed 5m ago", []event.Event{turn("designer", now.Add(-def-5*time.Minute), "/skein:focus")}, "", time.Time{}},
		{"an hour not yet lapsed after 59m", []event.Event{turn("designer", now.Add(-59*time.Minute), "/skein:focus 1h")}, "with you since 10:18Z until 11:18Z", now.Add(time.Minute)},
		{"an hour lapsed exactly now", []event.Event{turn("designer", now.Add(-time.Hour), "/skein:focus 1h")}, "", time.Time{}},
		{"unfocus with nothing before it", []event.Event{turn("designer", at, "/skein:unfocus")}, "", time.Time{}},
		{"another agent's focus", []event.Event{turn("builder", at, "/skein:focus 1h")}, "", time.Time{}},
		{"an ordinary prompt after the focus changes nothing", []event.Event{turn("designer", at, "/skein:focus 1h"), turn("designer", now.Add(-time.Minute), "thanks, and the header?")}, "with you since 11:12Z until 12:12Z", at.Add(time.Hour)},
	} {
		s := Of(c.evs, "designer", now, def)
		if s.Reason() != c.want || s.With != (c.want != "") || (c.want != "" && s.Until != c.until) {
			t.Errorf("%s: %+v %q, want %q", c.name, s, s.Reason(), c.want)
		}
	}
	if s := Of([]event.Event{turn("designer", now.Add(-time.Minute), "/skein:focus 1h")}, "designer", now, 0); s.With {
		t.Errorf("a roster with [talk] window = never opened a focus: %+v", s)
	}
}

// A length that is not one is reported back and opens nothing, never
// read as the default.
//
// What it costs when this fails: "/skein:focus 30" or "/skein:focus soon"
// holds the agent for a length the operator never asked for, or a stray
// "/skein:focus 99h" holds it for four days.
func TestAFocusLengthThatIsNotOneIsRefusedAndNeverDefaulted(t *testing.T) {
	for arg, why := range map[string]string{
		"soon":     `"soon" is not a length like 30m or 1h`,
		"30":       `"30" is not a length like 30m or 1h`,
		"1h 30m":   `"1h 30m" is more than one length: write it as 1h30m`,
		"0m":       `"0m" is not above zero`,
		"-5m":      `"-5m" is not above zero`,
		"8h1m":     `"8h1m" is over the longest focus, 8h`,
		"99h":      `"99h" is over the longest focus, 8h`,
		"30m,1h":   `"30m,1h" is not a length like 30m or 1h`,
		"1h to 2h": `"1h to 2h" is more than one length: write it as 1h30m`,
	} {
		c, ok := Parse("/skein:focus " + arg)
		if !ok || !c.Open || c.Err != why {
			t.Errorf("%q: %+v, %v; want the reason %q", arg, c, ok, why)
		}
		if s := Of([]event.Event{turn("designer", now.Add(-time.Minute), "/skein:focus "+arg)}, "designer", now, def); s.With {
			t.Errorf("%q opened the window: %+v", arg, s)
		}
		if got := c.Ack(def, now); !strings.HasPrefix(got, "Focus not set: "+why) {
			t.Errorf("%q: the line said back is %q", arg, got)
		}
	}
	// the longest one is allowed, and a refused line leaves the focus before it standing
	if c, ok := Parse("/skein:focus 8h"); !ok || c.Err != "" || c.Length != MaxFocus {
		t.Errorf("8h: %+v, %v", c, ok)
	}
	evs := []event.Event{turn("designer", now.Add(-10*time.Minute), "/skein:focus 1h"), turn("designer", now.Add(-time.Minute), "/skein:focus soon")}
	if s := Of(evs, "designer", now, def); !s.With || s.Until != now.Add(-10*time.Minute).Add(time.Hour) {
		t.Errorf("a refused line ended the focus before it: %+v", s)
	}
}

// The line the hook prints back, which the skill tells the agent to
// say, and Parse's other answers.
func TestTheLineSaidBackForEachCommand(t *testing.T) {
	for line, want := range map[string]string{
		"/skein:focus":        "Focused on you until 11:47Z",
		"/skein:focus 1h":     "Focused on you until 12:17Z",
		"/skein:unfocus":      "Focus released",
		"/skein:unfocus soon": "Focus released",
	} {
		c, ok := Parse(line)
		if !ok || c.Ack(def, now) != want {
			t.Errorf("%q: %+v %v %q, want %q", line, c, ok, c.Ack(def, now), want)
		}
	}
	c, _ := Parse("/skein:focus 1h")
	if got := c.Ack(0, now); got != "Focus not set: [talk] window is never in this roster, so skein holds nothing for a focus" {
		t.Errorf("a roster with no window: %q", got)
	}
	for _, line := range []string{"", "hello", "/skein", "/skein:", "/skein:team", "skein:focus"} {
		if _, ok := Parse(line); ok {
			t.Errorf("%q is a focus command", line)
		}
	}
}

// Events that cannot be read hold the agent and say why: with no turns to
// read, a focus cannot be told from none. So does a build that wired no
// events. A span with no events holds nothing.
//
// What it costs when this fails: an unreadable record reads as no one being
// there, and the loop parks a session the operator asked to focus on.
func TestUnreadEventsHoldTheAgent(t *testing.T) { //nolint:paralleltest // it wires the build's one event source
	at := time.Date(2026, 10, 28, 11, 0, 0, 0, time.UTC)
	d := paths.Dirs{State: isolate.TempDir(t)}
	restore := spec.RegisterEvents(nil)
	s := Read(d, "acme", "designer", at, 30*time.Minute)
	restore()
	if !s.With || !strings.Contains(s.Unread, spec.ErrNotRegistered.Error()) || !strings.Contains(s.Reason(), "its turns are unread") {
		t.Errorf("no events wired: %+v %q", s, s.Reason())
	}
	src := &kept{unread: []string{"the hook events of 2026-10-28: skein-engine did not answer"}}
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return src }))
	if s := Read(d, "acme", "designer", at, 30*time.Minute); !s.With || s.Unread == "" || !strings.Contains(s.Reason(), "its turns are unread") {
		t.Errorf("unread events: %+v %q", s, s.Reason())
	}
	src.unread = nil
	if s := Read(d, "acme", "designer", at, 30*time.Minute); s.With {
		t.Errorf("a span with no events is empty: %+v", s)
	}
}

// A held note waits while the agent is focused on, and is let go the
// moment focus ends, by /skein:unfocus or by time, from the hook events as
// the hook sent them. A note with no hold is never held.
//
// What it costs when this fails: a note held during focus is never
// delivered, or an agent is cut into mid-conversation by a note.
func TestAHeldNoteWaitsForTheFocusAndIsLetGoWhenItEnds(t *testing.T) { //nolint:paralleltest // it wires the build's one event source
	t0 := time.Date(2026, 10, 28, 11, 0, 0, 0, time.UTC)
	d := paths.Dirs{State: isolate.TempDir(t)}
	src := &kept{}
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return src }))
	put := func(at time.Time, head string) {
		src.events = append(src.events, event.Event{TS: at, Project: "acme", Agent: "designer", Kind: event.TurnStart, Src: "hook", Data: map[string]any{"head": head}})
	}
	held := []inbox.Note{{ID: "n1", From: "hub", Text: "62 is yours", Hold: "30m"}, {ID: "n2", From: "hub", Text: "63 is yours"}}
	plain := []inbox.Note{{ID: "n3", From: "hub", Text: "64 is yours"}}

	if Withholds(d, "acme", "designer", held, t0) {
		t.Error("held with no focus at all")
	}
	put(t0.Add(time.Minute), "can you look at the board") // an ordinary prompt
	if Withholds(d, "acme", "designer", held, t0.Add(2*time.Minute)) {
		t.Error("a typed prompt held the note")
	}
	put(t0.Add(3*time.Minute), "/skein:focus 1h")
	if !Withholds(d, "acme", "designer", held, t0.Add(4*time.Minute)) {
		t.Error("the note was not held during focus")
	}
	if Withholds(d, "acme", "designer", plain, t0.Add(4*time.Minute)) {
		t.Error("a note with no hold was held")
	}
	if Withholds(d, "acme", "builder", held, t0.Add(4*time.Minute)) {
		t.Error("another agent's focus held the note")
	}
	if !Withholds(d, "acme", "designer", held, t0.Add(62*time.Minute)) {
		t.Error("the note was let go before the hour was up")
	}
	if Withholds(d, "acme", "designer", held, t0.Add(63*time.Minute)) {
		t.Error("the note was held after the hour was up")
	}
	put(t0.Add(70*time.Minute), "/skein:focus")
	if !Withholds(d, "acme", "designer", held, t0.Add(71*time.Minute)) {
		t.Error("the note was not held during the second focus")
	}
	put(t0.Add(75*time.Minute), "/skein:unfocus")
	if Withholds(d, "acme", "designer", held, t0.Add(76*time.Minute)) {
		t.Error("the note was held after /skein:unfocus")
	}
}

// A focus is read from the events under the folders handed in, never
// under the environment's (#3455): one sent there holds the note, and
// another state folder's events, which hold no focus, hold nothing.
//
// What it costs when this fails: a command reads the operator's focus from
// another state folder than the one the hook wrote it in, and cuts into a
// conversation with a held note, or holds one that should go.
func TestAFocusIsReadUnderTheFoldersHandedIn(t *testing.T) { //nolint:paralleltest // it wires the build's one event source
	own, other := paths.Dirs{State: isolate.TempDir(t)}, paths.Dirs{State: isolate.TempDir(t)}
	t0 := time.Date(2026, 10, 28, 11, 0, 0, 0, time.UTC)
	focus := &kept{events: []event.Event{{TS: t0, Project: "acme", Agent: "designer", Kind: event.TurnStart, Src: "hook", Data: map[string]any{"head": "/skein:focus 1h"}}}}
	t.Cleanup(spec.RegisterEvents(func(state string) spec.EventSource {
		if state == own.State {
			return focus
		}
		return &kept{}
	}))
	held := []inbox.Note{{ID: "n1", From: "hub", Text: "62 is yours", Hold: "30m"}}
	if !Withholds(own, "acme", "designer", held, t0.Add(time.Minute)) {
		t.Errorf("a focus in the events under %s did not hold the note", own.State)
	}
	if Withholds(other, "acme", "designer", held, t0.Add(time.Minute)) {
		t.Error("another state folder's events, which hold no focus, held the note")
	}
}
