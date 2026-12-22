package proc

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	gp "github.com/birdtable/go-proc/proc"
)

// An Engine start that a Windows job refuses to let go says so and says the
// way out; any other failure is left in its own words.
//
// What it costs when this fails: a person in a terminal whose job lets
// nothing leave reads only of a "breakaway", and has no Engine and no next
// step.
func TestAnEngineAJobWillNotLetGoNamesTheWayOut(t *testing.T) {
	t.Parallel()
	err := startErr(fmt.Errorf("%w: a job outside the caller's own does not let it go", gp.ErrNoBreakaway))
	if !errors.Is(err, gp.ErrNoBreakaway) || !strings.Contains(err.Error(), "in a new terminal window") || !strings.Contains(err.Error(), "skein engine start --apply") {
		t.Errorf("a refused breakaway: %v, want it to name the way out", err)
	}
	other := errors.New("no such program")
	if got := startErr(other); got != other { //nolint:errorlint // the same error, not one that wraps it
		t.Errorf("another failure: %v, want it as it was", got)
	}
}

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
