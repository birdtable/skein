package cmd

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// parkOff is park's hand-off of hub through door: its code and whether
// the command ended there.
func parkOff(t *testing.T, door *fakeDoor) (int, bool) {
	t.Helper()
	dryRun(t, false)
	fl, _ := handFleet(t)
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	var ended bool
	_, code := capture(t, func() int {
		c, e := parkHanded(t.Context(), fl, ParkOptions{Name: "hub"})
		ended = e
		return c
	})
	return code, ended
}

// A park hands its close of hub to the fleet's worker, which parks it as
// the caller and re-reads it idle at its prompt there; a park the Engine
// took and never answered ends not ready, and the command never closes
// the session itself after that. With no Engine the command parks it, with no worker it refuses,
// and a dry run sends nothing.
//
// What it costs when this fails: a park the command and the worker both
// apply, or a park closed mid turn from a stale read.
func TestParkHandsItsCloseToTheWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the clock
	tick(t)
	door := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) {
		return spec.EngineApplied{Actions: []spec.EngineAction{{Action: "parked hub", Outcome: spec.EngineActionDone}}}, true
	}}
	if code, ended := parkOff(t, door); code != 0 || !ended {
		t.Errorf("a park the worker did: %d, ended %v", code, ended)
	}
	if c := door.sent[0]; c.Command != names.VerbPark || c.Args["agent"] != "hub" || c.Plan != parkPlan("acme", "hub").Digest() {
		t.Errorf("sent %+v, want park of hub", c)
	}
	for name, door := range map[string]*fakeDoor{
		"never answered":  {applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }},
		"sent then error": {applyErr: errors.New("read: connection reset by peer")},
	} {
		if code, ended := parkOff(t, door); code != 4 || !ended {
			t.Errorf("%s: %d, ended %v, want not ready, 4, and no close of the command's", name, code, ended)
		}
	}
	if code, ended := parkOff(t, &fakeDoor{}); code != 4 || !ended {
		t.Errorf("no worker: %d, ended %v, want a refusal, 4, and no close of the command's", code, ended)
	}
	if code, ended := parkOff(t, &fakeDoor{applyErr: spec.ErrEngineDown}); code != 4 || !ended {
		t.Errorf("no Engine, none that can be started: %d, ended %v, want a refusal, 4", code, ended)
	}
	dry := &fakeDoor{applied: door.applied}
	fl, _ := handFleet(t)
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return dry })
	dryRun(t, true)
	if capture(t, func() int { _, _ = parkHanded(t.Context(), fl, ParkOptions{Name: "hub"}); return 0 }); len(dry.sent) != 0 {
		t.Errorf("a dry run sent %v (R1)", dry.sent)
	}
}
