package observe

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unsure is a launcher that can't say of agent's session whether it runs:
// it answers err, or, where that is nil, neither held nor gone.
type unsure struct {
	*fake.Launcher
	agent string
	err   error
}

func (u unsure) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	if h.Agent == u.agent {
		return spec.Holding{Is: spec.HoldUnread}, h, u.err
	}
	return u.Launcher.State(ctx, h)
}

// Panes gives each agent's pane as its launcher said it, and the launcher's
// own error where it could not say.
//
// What it costs when this fails: an agent whose claude ended reads as one
// that runs, or one whose launcher did not answer reads as stopped and is
// started a second time.
func TestPanes(t *testing.T) {
	t.Parallel()
	agents := []string{"hub", "builder", "builder-2", "builder-3"}
	refused := errors.New("the server refused")
	exit := func(n int) *int { return &n }
	gone, held := spec.Holding{Is: spec.HoldGone}, spec.Holding{Is: spec.HoldHeld}
	all := func(p Pane) map[string]Pane {
		return map[string]Pane{"hub": p, "builder": p, "builder-2": p, "builder-3": p}
	}
	// each is every pane as it is, with hub's as given. builder-3 was never
	// started, so nothing is held of it.
	each := func(hub Pane) map[string]Pane {
		return map[string]Pane{"hub": hub, "builder": {Hold: spec.Holding{Is: spec.HoldGone, Exit: exit(0)}},
			"builder-2": {Hold: spec.Holding{Is: spec.HoldGone, Exit: exit(1)}}, "builder-3": {Hold: gone}}
	}
	for _, c := range []struct {
		name string
		with func(*fake.Launcher) spec.Launcher
		want map[string]Pane
	}{
		{"each as it is", func(f *fake.Launcher) spec.Launcher { return f }, each(Pane{Hold: held})},
		{"no list", func(f *fake.Launcher) spec.Launcher { f.Fail["list"] = refused; return f }, all(Pane{Err: refused})},
		{"a launcher not run", func(f *fake.Launcher) spec.Launcher { f.Fail["list"] = spec.ErrNotRun; return f }, all(Pane{Hold: gone})},
		{"one not said", func(f *fake.Launcher) spec.Launcher { return unsure{f, "hub", refused} }, each(Pane{Err: refused})},
		{"neither held nor gone", func(f *fake.Launcher) spec.Launcher { return unsure{f, "hub", nil} }, each(Pane{Err: errNeither})},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := fake.New()
			f.Fail = map[string]error{}
			for _, a := range agents[:3] {
				f.Hold("acme", a)
			}
			f.Hold("tidy", "builder-3") // another fleet's agent of the same name
			f.Exit("acme", "builder", 0)
			f.Exit("acme", "builder-2", 1)
			got := Panes(t.Context(), c.with(f), "acme", agents)
			if len(got) != len(agents) {
				t.Errorf("%d panes of %d agents: %v", len(got), len(agents), got)
			}
			for a, want := range c.want {
				g := got[a]
				if !errors.Is(g.Err, want.Err) {
					t.Errorf("%s: error %v, want %v", a, g.Err, want.Err)
				}
				if want.Err == nil && (g.Hold.Is != want.Hold.Is || !sameExit(g.Hold.Exit, want.Hold.Exit)) {
					t.Errorf("%s: %+v, want %+v", a, g.Hold, want.Hold)
				}
			}
		})
	}
}

func sameExit(a, b *int) bool {
	return a == b || a != nil && b != nil && *a == *b
}
