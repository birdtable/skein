package proc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/tooling/isolate"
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
	if !errors.Is(err, gp.ErrNoBreakaway) || !strings.Contains(err.Error(), "in a new terminal window") || !strings.Contains(err.Error(), reasons.StartEngine()) {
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
	exe := filepath.FromSlash("/box/skein/" + gp.LocalFileName("skein-engine"))
	d := engineDetached(exe, env, nil)
	if !d.Breakaway {
		t.Error("the Engine start does not break away: an Engine started inside a psmux pane dies when the pane closes")
	}
	if !d.AllowBreakaway {
		t.Error("the Engine start does not allow breakaway: the worker it starts cannot let a session host leave the Engine's job")
	}
	if d.Priority != gp.PriorityReset {
		t.Error("the Engine starts at its starter's priority: one a heavy job's command starts waits behind the builds")
	}
	if d.Path != exe || !slices.Equal(d.Env, env) {
		t.Errorf("the Engine start changed its program or environment: %+v", d)
	}
}

// endsAtOnce names, in a child's environment, this test binary run as an
// Engine that ends as it starts (TestMain).
const endsAtOnce = "PROC_TEST_ENDS_AT_ONCE"

// A started Engine's end is told once its process has ended, and its pid is
// the process's own. From a Windows job that lets no program leave it nothing
// is started and the refusal says so; the end is then read of the same
// process started in that job.
//
// What it costs when this fails: a command waits its whole 30 s on an Engine
// that ended at once.
func TestAStartedEnginesEndIsTold(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := append(testkit.Clean(os.Environ()), endsAtOnce+"=1")
	ran, err := StartEngine(exe, filepath.Join(isolate.TempDir(t), "engine", "out.log"), env)
	if errors.Is(err, gp.ErrNoBreakaway) { // these tests run in a Windows job that lets none leave, as an agent's shell does
		if ran.PID != 0 || ran.Ended != nil || !strings.Contains(err.Error(), NoWayOut) {
			t.Errorf("refused with %+v, saying %v", ran, err)
		}
		d := engineDetached(exe, env, nil)
		d.Breakaway = false
		var tree gp.Tree
		if tree, err = gp.Start(d); err == nil {
			ran = started(tree)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if ran.PID <= 0 || ran.PID == os.Getpid() {
		t.Errorf("its pid is %d", ran.PID)
	}
	select {
	case <-ran.Ended:
	case <-time.After(time.Minute): // a hang, not a limit
		t.Fatal("its end was not told")
	}
}
