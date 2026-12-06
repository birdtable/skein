package tmux

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: tmux answers for a Superset session, and a
// person is handed an attach line to a session that is not there.
func TestOpen(t *testing.T) {
	l := &Launcher{}
	c, ok := l.Open(spec.NewHandle("tmux", "hub", "acme_hub", nil))
	if want := []string{"tmux", "attach-session", "-t", "=acme_hub"}; !ok || !slices.Equal(c.Argv, want) {
		t.Errorf("Open(tmux handle) = %v, %v, want %v", c.Argv, ok, want)
	}
	for _, h := range []spec.Handle{
		spec.NewHandle("superset", "hub", "ws-1", nil),
		spec.NewHandle("tmux", "hub", "", nil),
	} {
		if c, ok := l.Open(h); ok {
			t.Errorf("Open(%+v) = %v, true, want false", h, c.Argv)
		}
	}
}
