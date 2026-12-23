package tmux

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A person goes into the agent's own session, at their own terminal: tmux
// attaches, or in a tmux client switches it, and they are told the keys that
// bring them back by their own prefix. A session that is gone, and another
// launcher's handle, are errors.
//
// What it costs when this fails: a person is taken into a session with no way
// out they know of, into another agent's, or tmux refuses to nest and they
// see nothing.
func TestAttachTakesAPersonIntoTheSession(t *testing.T) {
	dir := fakeTmux(t)
	l := &Launcher{Run: Exec}
	h := spec.NewHandle("tmux", "builder-2", "acme_builder-2", nil)
	if err := os.MkdirAll(filepath.Join(dir, "sessions", h.Key), 0o700); err != nil { // held, by no start, which a job that lets nothing leave it refuses
		t.Fatal(err)
	}
	for _, c := range []struct{ name, client, prefix, back, verb string }{
		{"outside tmux", "", "C-b", "ctrl+b, then d", "attach-session"},
		{"their own prefix", "", "M-Space", "alt+Space, then d", "attach-session"},
		{"no prefix read", "", "", "tmux's prefix (ctrl+b unless you changed it), then d", "attach-session"},
		{"inside tmux", "/tmp/tmux-1/default,1,0", "C-a", "ctrl+a, then L", "switch-client"},
	} {
		t.Setenv("TMUX", c.client)
		t.Setenv("SKEIN_FAKE_TMUX_PREFIX", c.prefix)
		if got := l.Back(t.Context(), h); got != c.back {
			t.Errorf("%s: Back is %q, want %q", c.name, got, c.back)
		}
		var out, errOut bytes.Buffer
		err := l.Attach(t.Context(), h, spec.Terminal{In: strings.NewReader("hi"), Out: &out, Err: &errOut})
		if want := c.verb + " " + h.Key + `, typed "hi"`; err != nil || strings.TrimSpace(out.String()) != want {
			t.Errorf("%s: %v, %q, want %q\n%s", c.name, err, out.String(), want, errOut.String())
		}
	}
	t.Setenv("TMUX", "")
	var errOut bytes.Buffer
	term := spec.Terminal{In: strings.NewReader(""), Out: &bytes.Buffer{}, Err: &errOut}
	gone := h
	gone.Key = "acme_gone"
	if err := l.Attach(t.Context(), gone, term); err == nil || !strings.Contains(errOut.String(), "can't find session") {
		t.Errorf("a session that is gone: %v, %q", err, errOut.String())
	}
	other := h
	other.Launcher = "superset"
	if err := l.Attach(t.Context(), other, term); err == nil {
		t.Error("another launcher's handle was attached to")
	}
}
