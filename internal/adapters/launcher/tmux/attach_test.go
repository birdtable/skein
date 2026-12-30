package tmux

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A person goes into the agent's own session, at their own terminal: tmux
// attaches, or in a tmux client switches it, and they are shown the keys that
// bring them back by their own prefix, inside the session. A session that is gone, and another
// launcher's handle, are errors.
//
// What it costs when this fails: a person is taken into a session with no way
// out they know of, into another agent's, or tmux refuses to nest and they
// see nothing.
func TestAttachTakesAPersonIntoTheSession(t *testing.T) {
	dir := fakeTmux(t)
	var shown []string
	l := &Launcher{Run: func(ctx context.Context, argv []string) ([]byte, error) {
		if argv[1] == "display-message" {
			shown = append(shown, argv[len(argv)-1])
		}
		return Exec(ctx, argv)
	}}
	h := spec.NewHandle("tmux", "builder-2", "acme_builder-2", nil)
	if err := os.MkdirAll(filepath.Join(dir, "sessions", h.Key), 0o700); err != nil { // held, by no start, which a job that lets nothing leave it refuses
		t.Fatal(err)
	}
	for _, c := range []struct{ name, client, prefix, back, verb string }{
		{"outside tmux", "", "C-b", "ctrl+b, then d", "attach-session"},
		{"their own prefix", "", "M-Space", "alt+Space, then d", "attach-session"},
		{"no prefix read", "", "", "tmux's prefix (ctrl+b unless you changed it), then d", "attach-session"},
		{"inside tmux", "/box/tmux-1/default,1,0", "C-a", "ctrl+a, then L", "switch-client"},
	} {
		t.Setenv("TMUX", c.client)
		t.Setenv("SKEIN_FAKE_TMUX_PREFIX", c.prefix)
		if got := l.Back(t.Context(), h); got != c.back {
			t.Errorf("%s: Back is %q, want %q", c.name, got, c.back)
		}
		var out, errOut bytes.Buffer
		shown = nil
		err := l.Attach(t.Context(), h, spec.Terminal{In: strings.NewReader("hi"), Out: &out, Err: &errOut})
		want := c.verb + " " + h.Key + `, typed "hi"`
		var switched []string
		if c.verb == "switch-client" {
			switched = []string{c.back + " goes back"}
		} else {
			want += "\nshown: " + c.back + " goes back"
		}
		if !slices.Equal(shown, switched) {
			t.Errorf("%s: shown after the switch: %q, want %q", c.name, shown, switched)
		}
		if err != nil || strings.TrimSpace(out.String()) != want {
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

// psmux is given the attach alone: whether it takes a second command in the
// same call is not known.
//
// What it costs when this fails: on a Windows PC no one gets into a session.
func TestAPsmuxAttachIsOneCommand(t *testing.T) {
	dir := fakeTmux(t)
	t.Setenv("TMUX", "")
	h := spec.NewHandle("tmux", "builder-2", "acme_builder-2", nil)
	if err := os.MkdirAll(filepath.Join(dir, "sessions", h.Key), 0o700); err != nil {
		t.Fatal(err)
	}
	l := &Launcher{Run: func(context.Context, []string) ([]byte, error) { return []byte("tmux v3.4.0\n"), nil }}
	var out bytes.Buffer
	err := l.Attach(t.Context(), h, spec.Terminal{In: strings.NewReader(""), Out: &out, Err: &bytes.Buffer{}})
	if want := "attach-session " + h.Key + `, typed ""`; err != nil || strings.TrimSpace(out.String()) != want {
		t.Errorf("Attach: %v, %q, want %q", err, out.String(), want)
	}
}

// In a tmux client the key named is one the tmux in use binds: the one bound to
// the session before, and where none is, as in psmux, the one that lists them.
// It is said again once the client has switched.
//
// What it costs when this fails: a person presses a key that does nothing, and
// does not find the way back.
func TestTheWayBackIsAKeyThisTmuxBinds(t *testing.T) {
	t.Setenv("TMUX", "a-tmux-client")
	for _, c := range []struct{ name, keys, back string }{
		{"tmux", "bind-key    -T prefix d detach-client\nbind-key    -T prefix L switch-client -l\n", "ctrl+b, then L"},
		{"its own binding", "bind-key -r -T prefix Tab switch-client -l\n", "ctrl+b, then Tab"},
		{"psmux", "bind-key -T prefix d detach-client\nbind-key -T prefix s choose-session\n", "ctrl+b, then s"},
	} {
		l := &Launcher{Run: func(_ context.Context, argv []string) ([]byte, error) {
			if argv[1] == "list-keys" {
				return []byte(c.keys), nil
			}
			return []byte("C-b\n"), nil
		}}
		if got := l.Back(t.Context(), spec.Handle{}); got != c.back {
			t.Errorf("%s: Back is %q, want %q", c.name, got, c.back)
		}
	}
}
