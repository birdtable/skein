package fake

import (
	"context"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: the fake answers for a session it does not
// hold, or for another launcher's, and a test above it passes for the wrong
// reason.
func TestOpen(t *testing.T) {
	f := New()
	h, err := f.Start(context.Background(), "acme", "hub", spec.Command{})
	if err != nil {
		t.Fatal(err)
	}
	c, ok := f.Open(h)
	if want := []string{"fake", "open", h.Key}; !ok || !slices.Equal(c.Argv, want) {
		t.Errorf("Open(held) = %v, %v, want %v", c.Argv, ok, want)
	}
	for name, other := range map[string]spec.Handle{
		"another launcher's": spec.NewHandle("tmux", "hub", h.Key, nil),
		"one not held":       spec.NewHandle("fake", "hub", "acme_gone", nil),
	} {
		if c, ok := f.Open(other); ok {
			t.Errorf("Open(%s) = %v, true, want false", name, c.Argv)
		}
	}
}
