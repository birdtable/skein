package hook

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A session idle at its prompt reaches no Stop, so the Stop's block
// never hands it a note, and FileChanged, its only other wake, rides the
// OS's file events, which a loaded fseventsd drops. The Stop's second entry
// waits instead, reading the watched files by size and time, and wakes the
// session with exit 2 when a note lands, with no file event at all.
// It stops waiting, saying nothing, once a newer stop's wait takes over or
// the session it runs under ends.
//
// What it costs when this fails: an idle agent's note sits held until a
// later write happens to fire FileChanged, and send refuses with "its hook
// has not delivered".
//
//nolint:paralleltest // serial: newFixture sets the environment
func TestTheStopWaitsAndWakesWithNoFileEvent(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Watchers = watchers(x.d.Dirs, x.d.Says, func(spec.Event, map[string]any) {})
	ended := false
	x.d.Wait = WaitClock{Poll: time.Millisecond, Limit: time.Minute, Ended: func() bool { return ended }}
	post := func(id, text string) {
		t.Helper()
		if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: id, At: at, From: "hub", Text: text}); err != nil {
			t.Fatal(err)
		}
	}

	// the note is posted while the session sits idle, and no FileChanged follows
	polls := 0
	x.d.Wait.Sleep = func(time.Duration) {
		if polls++; polls == 3 {
			post("send-1", "take #12")
		}
	}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 2 || !strings.Contains(x.err.String(), "take #12") {
		t.Fatalf("the wait did not wake the idle session: exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 0 {
		t.Errorf("%d note(s) still held after the wait delivered them", n)
	}

	// a note already held as the wait begins is handed over at its first look
	post("send-0", "and #14")
	x.d.Wait.Sleep = func(time.Duration) {}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 2 || !strings.Contains(x.err.String(), "#14") {
		t.Errorf("the wait missed a note held as it began: exit %d, %q", code, x.err.String())
	}

	// a newer stop's wait takes over: this one ends, saying nothing
	polls = 0
	x.d.Wait.Sleep = func(time.Duration) {
		if polls++; polls == 2 {
			if err := claimWait(x.d, "a newer stop"); err != nil {
				t.Fatal(err)
			}
			post("send-2", "take #13")
		}
	}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 0 || x.err.Len() != 0 {
		t.Errorf("a replaced wait woke the session: exit %d, %q", code, x.err.String())
	}

	// the session ends, and its process with it: its wait ends too
	x.d.Wait.Sleep = func(time.Duration) { ended = true }
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 0 {
		t.Errorf("the wait outlived its session: exit %d", code)
	}

	// the entry is in the plugin, run in the background: the runtime writes
	// a Stop entry the spec names a rewake as a second, async entry
	if w, ok := Plugin(skeinAt).Rewake[EvStop]; !ok || w != WaitAtStop {
		t.Errorf("the plugin has no Stop wait entry: %q, %v", w, ok)
	}
}

// claude -p answers one prompt and ends, but not while an asyncRewake hook
// still runs, so in print mode the Stop's wait starts nothing: it returns at
// once, and a held note stays for the Stop's first entry to hand over.
//
// What it costs when this fails: every claude -p run that loads skein's
// hooks hangs until the hook's timeout.
func TestTheStopWaitStartsNothingInPrintMode(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Watchers = watchers(x.d.Dirs, x.d.Says, func(spec.Event, map[string]any) {})
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
	x.d.Wait.Sleep = func(time.Duration) { t.Fatal("a wait started in print mode") }
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
		t.Fatal(err)
	}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 0 || x.err.Len() != 0 {
		t.Fatalf("print mode: exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 1 {
		t.Errorf("%d note(s) held for the Stop, want 1", n)
	}
}

// The small hook program waits itself and starts skein to look: the same
// line with EnvLook set says what is held and takes it, or says nothing, at
// once either way, with the agent's wait left the small program's.
//
// What it costs when this fails: a look waits beside the wait that started
// it and takes its place, or a note wakes the small program and no one else.
func TestALookSaysWhatIsHeldAndWaitsForNothing(t *testing.T) { //nolint:paralleltest // its fixture sets the environment
	x := newFixture(t, "builder-2", "building")
	x.d.Watchers = watchers(x.d.Dirs, x.d.Says, func(spec.Event, map[string]any) {})
	x.d.Wait.Sleep = func(time.Duration) { t.Fatal("a look waited") }
	env := hookask.EnvFrom(func(k string) string { return map[string]string{hookask.EnvLook: "1"}[k] })
	x.d.Env.Look = env.Look
	if err := claimWait(x.d, "the small program"); err != nil {
		t.Fatal(err)
	}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 0 || x.err.Len() != 0 {
		t.Errorf("nothing held: exit %d, %q", code, x.err.String())
	}
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
		t.Fatal(err)
	}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 2 || !strings.Contains(x.err.String(), "take #12") {
		t.Errorf("a note held: exit %d, %q", code, x.err.String())
	}
	if n, err := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 0 || err != nil {
		t.Errorf("%d note(s) still held after the look said them, %v", n, err)
	}
	if !inbox.WaitHeld(x.d.Dirs, "acme", "builder-2", "the small program") {
		t.Error("the look took the agent's wait from the small program")
	}
}
