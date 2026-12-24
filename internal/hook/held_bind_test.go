package hook

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A note posted between a start and its session's bind changes no file the
// session watches yet, so no FileChanged carries it. The second SessionStart
// entry delivers it at the bind, once, with exit 2 so an idle session wakes,
// and never the notes the start's first prompt carried, even before the
// launch took them.
//
// What it costs when this fails: the note waits until something else
// changes the inbox, while send says its hook has not delivered it and the
// sender goes round the cap with a direct message; or the first prompt's
// notes are read twice.
func TestHeldUntilBind(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	for _, n := range []inbox.Note{{ID: "1", At: at, From: "hub", Text: "take #12"}, {ID: "2", At: at, From: "hub", Text: "and #13 after it"}} {
		if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", n); err != nil {
			t.Fatal(err)
		}
	}
	// the start carried line 1 as its first prompt, and its launch has not
	// taken it yet; line 2 came after
	x.d.Env.Carried = EnvFrom(func(k string) string { return map[string]string{spec.EnvCarried: "1"}[k] }).Carried
	if x.d.Env.Carried != 1 {
		t.Fatalf("%s read as %d", spec.EnvCarried, x.d.Env.Carried)
	}
	start := `{"hook_event_name":"SessionStart","session_id":"5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a","source":"startup"}`

	if code := x.run(EvSessionStart, "", start); code != 0 || strings.Contains(x.err.String(), "#13") {
		t.Fatalf("the brief's entry woke: exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 2 {
		t.Fatalf("the brief's entry took notes: %d held, want 2", n)
	}
	code := x.run(EvSessionStart, WakeAtBind, start)
	if code != 2 || !strings.Contains(x.err.String(), "and #13 after it") {
		t.Fatalf("the bind did not deliver the note held while it started: exit %d, %q", code, x.err.String())
	}
	if strings.Contains(x.err.String(), "take #12") {
		t.Errorf("the bind delivered the first prompt's note again: %q", x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 0 {
		t.Errorf("a note the bind delivered is still held: %d", n)
	}
	if code := x.run(EvSessionStart, WakeAtBind, start); code != 0 || x.err.Len() != 0 {
		t.Errorf("a second bind delivered again: exit %d, %q", code, x.err.String())
	}

	// a session skein did not start is left alone
	x.d.Env.Project = ""
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "3", At: at, From: "hub", Text: "later"}); err != nil {
		t.Fatal(err)
	}
	if code := x.run(EvSessionStart, WakeAtBind, start); code != 0 || x.err.Len() != 0 {
		t.Errorf("a session skein did not start was woken: exit %d", code)
	}
}

// The bind's entry is SessionStart's rewake, the second entry the runtime
// writes asyncRewake as FileChanged's is, after the brief's, which answers
// first, within the brief's budget, and wakes nothing; the bind's has the
// brief's budget and time to look after it.
func TestHeldUntilBindEntry(t *testing.T) {
	s := Plugin("/usr/local/bin/skein")
	if w, ok := s.Rewake[EvSessionStart]; !ok || w != WakeAtBind {
		t.Fatalf("SessionStart wakes by %q (%v)", w, ok)
	}
	if s.Budget(EvSessionStart, "") != timeoutBrief || s.Budget(EvSessionStart, WakeAtBind) != timeoutBind {
		t.Errorf("the brief's budget %d, the bind's %d", s.Budget(EvSessionStart, ""), s.Budget(EvSessionStart, WakeAtBind))
	}
}
