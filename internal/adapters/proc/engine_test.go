package proc

import (
	"slices"
	"testing"
)

// StartEngine starts the Engine broken out of every job the starting command
// sits in (Breakaway), and lets the worker it starts, and the session host
// below that, break away in turn (AllowBreakaway); it keeps the program and
// environment it was handed.
//
// What it costs when this fails: an Engine a skein command auto-starts inside a
// psmux pane dies when that pane closes, or the worker it starts cannot let a
// session host leave the Engine's job, so every agent session dies on Windows.
func TestTheEngineStartsBrokenAwayAndAllowsBreakaway(t *testing.T) {
	t.Parallel()
	env := []string{"A=1", "B=2"}
	d := engineDetached("C:/skein/skein-engine.exe", env, nil)
	if !d.Breakaway {
		t.Error("the Engine start does not break away: an Engine started inside a psmux pane dies when the pane closes")
	}
	if !d.AllowBreakaway {
		t.Error("the Engine start does not allow breakaway: the worker it starts cannot let a session host leave the Engine's job")
	}
	if d.Path != "C:/skein/skein-engine.exe" || !slices.Equal(d.Env, env) {
		t.Errorf("the Engine start changed its program or environment: %+v", d)
	}
}
