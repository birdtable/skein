package superset

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: Superset answers for a tmux session, and a
// person is handed a workspace to open that does not exist.
func TestOpen(t *testing.T) {
	l := &Launcher{}
	c, ok := l.Open(spec.NewHandle("superset", "hub", "ws-1", nil))
	if want := []string{"superset", "workspaces", "open", "ws-1", "--local"}; !ok || !slices.Equal(c.Argv, want) {
		t.Errorf("Open(superset handle) = %v, %v, want %v", c.Argv, ok, want)
	}
	for _, h := range []spec.Handle{
		spec.NewHandle("tmux", "hub", "acme_hub", nil),
		spec.NewHandle("superset", "hub", "", nil),
	} {
		if c, ok := l.Open(h); ok {
			t.Errorf("Open(%+v) = %v, true, want false", h, c.Argv)
		}
	}
}
