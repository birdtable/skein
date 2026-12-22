package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// tryRun is one try of run's for builder-2, handed through door: started,
// its reason, handed, its error, and what the door was sent.
func tryRun(t *testing.T, door *fakeDoor) (bool, string, bool, error) {
	t.Helper()
	fl, keep := handFleet(t)
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	var done, handed bool
	var reason string
	var err error
	capture(t, func() int {
		done, reason, handed, err = handRun(t.Context(), fl, RunOptions{Kind: "builder", Task: "#7"}, "builder-2", keep)
		return 0
	})
	return done, reason, handed, err
}

// Each try of run's hands its plan, the instance under the name the
// command chose, to the worker: a start ends the wait, a refusal keeps it
// going with the worker's reason, and a Command taken and not answered
// ends run not ready, never a second start from the command. An Engine
// that took nothing, or is down and can't be started, refuses the try.
//
// What it costs when this fails: run <kind> starts two instances, one the
// worker's and one the command's, or waits on a start that happened.
func TestRunHandsEachTryToTheWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the clock
	tick(t)
	answer := func(a spec.EngineApplied) *fakeDoor {
		return &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return a, true }}
	}
	started := answer(spec.EngineApplied{Actions: []spec.EngineAction{{Action: "started builder-2", Outcome: spec.EngineActionDone}}})
	if done, _, handed, err := tryRun(t, started); !done || !handed || err != nil {
		t.Errorf("a start: done %v, handed %v, %v", done, handed, err)
	}
	if c := started.sent[0]; c.Command != names.Run || c.Args["name"] != "builder-2" || c.Args["kind"] != "builder" || c.Args["task"] != "#7" {
		t.Errorf("sent %+v, want run of builder as builder-2 with its task", c)
	}
	held := answer(spec.EngineApplied{Code: 5, Actions: []spec.EngineAction{{Action: "refused builder-2", Outcome: spec.EngineActionRefused, Reason: "the cap: 4 of 4"}}})
	if done, reason, handed, err := tryRun(t, held); done || !handed || err != nil || reason != "the cap: 4 of 4" {
		t.Errorf("a refusal: done %v, handed %v, %q, %v", done, handed, reason, err)
	}
	for name, door := range map[string]*fakeDoor{
		"never answered":  {applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }},
		"sent then error": {applyErr: errors.New("read: connection reset by peer")},
	} {
		done, _, handed, err := tryRun(t, door)
		if done || !handed || !errors.Is(err, errNotAnswered) {
			t.Errorf("%s: done %v, handed %v, %v", name, done, handed, err)
		}
		if _, code := capture(t, func() int { return notStarted("builder-2", err) }); code != 4 {
			t.Errorf("%s: run ends %d, want not ready, 4", name, code)
		}
	}
	_, _, handed, err := tryRun(t, &fakeDoor{})
	if !handed || !errors.Is(err, enginecmd.ErrUntaken) {
		t.Errorf("no worker: handed %v, %v, want a refusal and no try of the command's own", handed, err)
	}
	if _, code := capture(t, func() int { return notStarted("builder-2", err) }); code != 4 {
		t.Errorf("no worker: run ends %d, want not ready, 4", code)
	}
	_, _, handed, err = tryRun(t, &fakeDoor{applyErr: spec.ErrEngineDown})
	if !handed || !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("no Engine, none that can be started: handed %v, %v, want a refusal and no try of the command's own", handed, err)
	}
	if out, code := capture(t, func() int { return notStarted("builder-2", err) }); code != 4 || !strings.Contains(out, "Start it: skein engine start") {
		t.Errorf("no Engine: run ends %d, want not ready, 4, saying how to start it:\n%s", code, out)
	}
}

// In the worker, run's try takes the name the Command carries, so its
// plan is the caller's, and the refusal it ends on is kept as what the
// Command did, never written: the command that waits writes how it ends.
//
// What it costs when this fails: every hand-off of run finds the fleet
// moved, or the run log says a run was refused twice.
func TestTheWorkersRunIsTheCallersTry(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	if n := runName(t.Context(), "builder"); len(n) != len("builder-0000") {
		t.Errorf("a command's run is named %q, want builder- and four hex", n)
	}
	a := &acting{digest: "d", args: map[string]string{"name": "builder-2"}}
	act.Store(a)
	t.Cleanup(func() { act.Store(nil) })
	if n := runName(t.Context(), "builder"); n != "builder-2" {
		t.Errorf("the worker's run is named %q, want the Command's builder-2", n)
	}
	wrote := 0
	write := toldOrWritten(func(string, string) error { wrote++; return nil })
	if err := write("/box/state", "refused builder-2"); err != nil || wrote != 0 || len(a.told) != 1 {
		t.Errorf("the worker's refusal: %v, %d written, told %v", err, wrote, a.told)
	}
}
