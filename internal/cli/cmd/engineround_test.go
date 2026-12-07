package cmd

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// engined is acme with one builder to start and an Engine whose worker is
// this process: before runs between the caller's hand-off and the worker's
// apply.
func engined(t *testing.T, before func()) (*project, *fakeDoor) {
	t.Helper()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	door := &fakeDoor{upAt: 1}
	done := map[string]spec.EngineApplied{}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if a, ok := done[c.ID]; ok {
			return a, true
		}
		if before != nil {
			before()
		}
		done[c.ID] = doCommand(context.Background(), p.file, c)
		return done[c.ID], true
	}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	return p, door
}

// up --apply's round is applied by the Engine's worker, once, an agent an
// earlier stop held among it, and the command ends as the worker did.
//
// What it costs when this fails: up starts sessions beside the Engine that
// owns the fleet, or the worker and the command both start one.
func TestUpAppliesThroughTheEnginesWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	held, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.HoldStopped(held, []string{"builder"}, "operator", time.Now()); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(door.sent) != 1 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d, %d sent, starts %v\n%s", code, len(door.sent), p.starts(), out)
	}
	if c := door.sent[0]; c.Command != names.Up || c.Caller != "" || c.Fleet != "acme" {
		t.Errorf("sent %+v", c)
	}
	says(t, "up", out, "the Engine's worker applied it")
}

// A stop made after up handed its plan on stands: the worker lifts no
// hold, and applies nothing of a plan the fleet has moved from.
//
// What it costs when this fails: an agent a person just stopped is started
// again by an up that was typed before the stop.
func TestTheWorkersUpLiftsNoLaterStop(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var held string
	p, _ := engined(t, func() {
		if err := plan.HoldStopped(held, []string{"builder"}, "operator", time.Now()); err != nil {
			t.Fatal(err)
		}
	})
	held, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	holds, err := plan.ReadStopped(held)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := holds["builder"]; !ok || code == 0 || len(p.starts()) != 0 {
		t.Errorf("exit %d, holds %v, starts %v: want the stop standing and nothing started\n%s", code, holds, p.starts(), out)
	}
}

// release --apply by an agent goes to the worker under that agent's name,
// and what came of the nudge comes back to the caller.
//
// What it costs when this fails: a lead reads "applied" with no word of
// whether its agent's hook was handed the note, or the worker releases as
// nobody.
func TestReleaseGoesThroughTheEngineAsItsCaller(t *testing.T) {
	p, door := engined(t, nil)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	if err := inbox.Post(envDirs(t), "acme", "builder", inbox.Note{ID: "send-1", At: fleetNow(), From: "hub", Text: "run the final check"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_AGENT", "builder")
	out, code := capture(t, func() int { return Release(ReleaseOptions{File: p.file, Name: "builder"}) })
	if len(door.sent) != 2 {
		t.Fatalf("release: %d Commands sent, want up's and its own\n%s", len(door.sent), out)
	}
	if c := door.sent[1]; c.Command != names.Release || c.Caller != "builder" || c.Args["agent"] != "builder" {
		t.Errorf("sent %+v", c)
	}
	if code != 0 {
		t.Errorf("exit %d\n%s", code, out)
	}
	says(t, "release", out, "nudged builder:", "not yet confirmed as read", "the Engine's worker applied it")
}

// An up the Engine took and never answered starts nothing of its own.
//
// What it costs when this fails: a second session beside the worker's.
func TestAnUnansweredUpStartsNothingItself(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, the clock and con.DryRun()
	p, door := engined(t, nil)
	door.applied = func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }
	tick(t)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 4 || len(p.starts()) != 0 {
		t.Errorf("exit %d, starts %v, want 4 and none\n%s", code, p.starts(), out)
	}
}
