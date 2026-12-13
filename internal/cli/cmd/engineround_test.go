package cmd

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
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
// earlier stop held among it: one Command, naming the hold the worker
// lifts, and the command ends as the worker did.
//
// What it costs when this fails: up starts sessions beside the Engine that
// owns the fleet, or the worker and the command both start one.
func TestUpAppliesThroughTheEnginesWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	held := holdsOf(envDirs(t), "acme")
	if err := held.HoldStopped([]string{"builder"}, "operator", time.Now()); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(door.sent) != 1 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d, %d sent, starts %v\n%s", code, len(door.sent), p.starts(), out)
	}
	if c := door.sent[0]; c.Command != names.Up || c.Caller != "" || c.Fleet != "acme" || !strings.HasPrefix(c.Args[argHolds], "builder@") {
		t.Errorf("sent %+v, want up's, naming builder's hold", c)
	}
	says(t, "up", out, "builder, held down by a stop", "the Engine's worker applied it", "the roster runs")
}

// A stop's hold that up --apply or start --apply lifts stands until the
// Engine's worker applies the command, in the fleet's turn: a round that
// reads the holds between the hand-off and the apply finds the agent still
// held and leaves it, and the command starts it once and ends done.
//
// What it costs when this fails: a round starts the released agent before
// the command's own Command, which finds the fleet moved and ends not ready
// (4), its answer telling the round's start and lines as its own.
func TestALiftWaitsForItsWorkersTurn(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	for name, command := range liftingCommands() { //nolint:paralleltest // serial: each swaps EngineDoor and con.DryRun()
		t.Run(name, func(t *testing.T) {
			between := map[string]bool{}
			p, _ := engined(t, func() {
				holds, err := holdsOf(envDirs(t), "acme").ReadStopped()
				if err != nil {
					t.Fatal(err)
				}
				_, between["builder"] = holds["builder"]
			})
			held := holdsOf(envDirs(t), "acme")
			if err := held.HoldStopped([]string{"builder"}, "operator", time.Now()); err != nil {
				t.Fatal(err)
			}
			out, code := capture(t, func() int { return command(envDirs(t), p.file) })
			holds, err := held.ReadStopped()
			if err != nil {
				t.Fatal(err)
			}
			if _, still := holds["builder"]; !between["builder"] || still || code != 0 || len(p.starts()) != 1 {
				t.Errorf("held between the hand-off and the apply %v, held after %v, exit %d, starts %v: want held, then lifted, 0 and one\n%s", between["builder"], still, code, p.starts(), out)
			}
		})
	}
}

// A second stop of the agent, made between up's or start's hand-off and the
// worker's apply, stands: the worker lifts only the hold its caller named,
// which is gone, so it lifts nothing, starts nothing and says the hold.
//
// What it costs when this fails: a person stops an agent again while an up
// typed before it is handed on, and the up lifts the new stop and starts
// the agent anyway.
func TestASecondStopMadeAfterTheHandOffStands(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	for name, command := range liftingCommands() { //nolint:paralleltest // serial: each swaps EngineDoor and con.DryRun()
		t.Run(name, func(t *testing.T) {
			again := time.Now().Add(time.Minute)
			p, _ := engined(t, func() {
				if err := holdsOf(envDirs(t), "acme").HoldStopped([]string{"builder"}, "operator", again); err != nil {
					t.Fatal(err)
				}
			})
			held := holdsOf(envDirs(t), "acme")
			if err := held.HoldStopped([]string{"builder"}, "operator", time.Now()); err != nil {
				t.Fatal(err)
			}
			out, code := capture(t, func() int { return command(envDirs(t), p.file) })
			holds, err := held.ReadStopped()
			if err != nil {
				t.Fatal(err)
			}
			if h, still := holds["builder"]; !still || !h.At.Equal(again.UTC()) || len(p.starts()) != 0 || !strings.Contains(out, "held down by") {
				t.Errorf("hold %+v (kept %v), exit %d, starts %v: want the second stop kept, nothing started, and the hold said\n%s", h, still, code, p.starts(), out)
			}
		})
	}
}

// liftingCommands is each command that lifts a stop's hold and starts, run
// against the roster at file.
func liftingCommands() map[string]func(d paths.Dirs, file string) int {
	return map[string]func(d paths.Dirs, file string) int{
		"up":    func(d paths.Dirs, file string) int { return Up(d, PlanOptions{File: file}) },
		"start": func(_ paths.Dirs, file string) int { return Start(StartOptions{File: file, Name: "builder"}) },
	}
}

// The run log's lines a round writes while a Command is applied are
// written and never told as the Command's; a Command's own are both.
//
// What it costs when this fails: a Command that waited for the fleet's
// turn answers with the round's start and failures as its own, and its
// caller ends on a refusal that was never its.
func TestARoundsLinesAreNotTheCommandsAnswer(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, parkRoster)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatalf("open: exit %d", code)
	}
	a := &acting{}
	act.Store(a)
	t.Cleanup(func() { act.Store(nil) })
	line := ledger.Line{At: time.Now(), Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"}.Spec()
	fl.AsRound()
	if err := tee(plan.LedgerLog(fl.Dirs), fl.Watching)(line); err != nil || len(a.told) != 0 {
		t.Errorf("a round's line: %v, told %v, want written and not told", err, a.told)
	}
	fl.Watching = false
	if err := tee(plan.LedgerLog(fl.Dirs), fl.Watching)(line); err != nil || len(a.told) != 1 {
		t.Errorf("the Command's line: %v, told %v, want written and told", err, a.told)
	}
}

// start --apply's release of a stop's hold is the worker's: with an Engine
// that takes nothing, or one down that can't be started, the command is
// refused and the hold stands, and a worker's own start releases none.
//
// What it costs when this fails: a command writes the holds beside the
// worker that owns them, with no lock between the two.
func TestTheStopHoldIsReleasedByTheEnginesWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	held := holdsOf(envDirs(t), "acme")
	hold := func() {
		if err := held.HoldStopped([]string{"builder"}, "operator", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	still := func() bool {
		holds, err := held.ReadStopped()
		if err != nil {
			t.Fatal(err)
		}
		_, ok := holds["builder"]
		return ok
	}
	hold()
	take := door.applied
	door.applied = nil
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 4 || !still() || len(p.starts()) != 0 {
		t.Errorf("no worker: exit %d, held %v, starts %v, want 4, held and none\n%s", code, still(), p.starts(), out)
	}
	engineHere(t, door, &fakeEngineUnit{}) // no unit, and no program beside the test
	door.applied, door.applyErr = take, spec.ErrEngineDown
	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 4 || !still() || len(p.starts()) != 0 || !strings.Contains(out, "Start it: skein engine start") {
		t.Errorf("no Engine: exit %d, held %v, starts %v, want 4, held, none and how to start it\n%s", code, still(), p.starts(), out)
	}
	door.applyErr, door.sent = nil, nil
	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 || still() || len(door.sent) != 1 || door.sent[0].Command != names.Start || !strings.HasPrefix(door.sent[0].Args[argHolds], "builder@") || len(p.starts()) != 1 {
		t.Errorf("taken: exit %d, held %v, sent %+v, starts %v\n%s", code, still(), door.sent, p.starts(), out)
	}
}

// A stop made after up handed its plan on stands: the worker lifts no
// hold, and applies nothing of a plan the fleet has moved from.
//
// What it costs when this fails: an agent a person just stopped is started
// again by an up that was typed before the stop.
func TestTheWorkersUpLiftsNoLaterStop(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, _ := engined(t, func() {
		if err := holdsOf(envDirs(t), "acme").HoldStopped([]string{"builder"}, "operator", time.Now()); err != nil {
			t.Fatal(err)
		}
	})
	held := holdsOf(envDirs(t), "acme")
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	holds, err := held.ReadStopped()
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
	says(t, "release", out, "nudged builder:", "handed to its hook", "the Engine's worker applied it")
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

// send --apply's wake of a down agent is applied by the Engine's worker, as
// release's Command; the note is posted by the send itself.
//
// What it costs when this fails: a send starts a session beside the Engine
// that owns the fleet.
func TestSendsWakeGoesThroughTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "run the final check"}) })
	if code != 0 || len(door.sent) != 1 || len(p.starts()) != 1 {
		t.Fatalf("send: exit %d, %d sent, starts %v\n%s", code, len(door.sent), p.starts(), out)
	}
	if c := door.sent[0]; c.Command != names.Release || c.Args["agent"] != "builder" {
		t.Errorf("sent %+v", c)
	}
}

// acmeBuilder is the builder of p as remove and team name it to Life.
func acmeBuilder(t *testing.T, p *project) Target {
	t.Helper()
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatalf("open: exit %d", code)
	}
	a, ok := fl.Roster.Agent("builder")
	if !ok {
		t.Fatal("no builder")
	}
	return target(t.Context(), envDirs(t), fl.Roster, a)
}

// team's restart starts through the Engine's worker.
//
// What it costs when this fails: a changed team starts its sessions beside
// the Engine that owns the fleet.
func TestLifesStartGoesThroughTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	tg := acmeBuilder(t, p)
	var err error
	out, _ := capture(t, func() int { err = machineLife{}.Start(context.Background(), tg, false); return 0 })
	if err != nil || len(door.sent) != 1 || door.sent[0].Command != lifeStart || len(p.starts()) != 1 {
		t.Fatalf("start: %v, sent %+v, starts %v\n%s", err, door.sent, p.starts(), out)
	}
}

// remove's stand-down goes to the worker, which writes its hold, so the
// caller writes none, and the worker's refusal is the error remove reports.
//
// What it costs when this fails: remove writes an agent out of the roster
// while its unsaved work keeps it running.
func TestLifesStandDownCarriesTheWorkersRefusal(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	tg := acmeBuilder(t, p)
	tg.Hold = true
	held := holdsOf(envDirs(t), "acme")
	var heldFirst bool
	door.applied = func(spec.EngineCommand) (spec.EngineApplied, bool) {
		holds, err := held.ReadStopped()
		_, heldFirst = holds["builder"]
		heldFirst = heldFirst && err == nil
		return spec.EngineApplied{Code: 3, Actions: []spec.EngineAction{{Action: "refused", Outcome: spec.EngineActionRefused, Reason: "two commits are not pushed"}}}, true
	}
	var err error
	out, _ := capture(t, func() int { err = machineLife{}.StandDown(context.Background(), tg); return 0 })
	if err == nil || heldFirst || len(door.sent) != 1 || door.sent[0].Command != lifeStandDown {
		t.Fatalf("stand-down: err %v, held first %v, sent %+v\n%s", err, heldFirst, door.sent, out)
	}
	says(t, "stand-down", out, "two commits are not pushed")
}

// The worker's stand-down of an agent that does not run ends clean, and
// holds it down where remove asks.
//
// What it costs when this fails: remove through the Engine never finishes.
func TestTheWorkerStandsDown(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	tg := acmeBuilder(t, p)
	tg.Hold = true
	var err error
	out, _ := capture(t, func() int { err = machineLife{}.StandDown(context.Background(), tg); return 0 })
	if err != nil || len(door.sent) != 1 {
		t.Fatalf("stand-down: %v, %d sent\n%s", err, len(door.sent), out)
	}
	path := holdsOf(envDirs(t), "acme")
	holds, err := path.ReadStopped()
	if _, held := holds["builder"]; err != nil || !held {
		t.Errorf("the worker held nothing: %v %v", holds, err)
	}
}

// An Engine whose answer can't be read refuses up --apply and start
// --apply, naming what was unread, and nothing starts; a dry run still
// plans.
//
// What it costs when this fails: up or start applies itself beside a
// worker that may be mid round, and the agent starts twice.
func TestAnUnreadEngineRefusesUpAndStart(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	door.err = errors.New("the socket answered garbage")
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 4 || len(p.starts()) != 0 || len(door.sent) != 0 {
		t.Fatalf("up: exit %d, starts %v, %d sent; want 4, none\n%s", code, p.starts(), len(door.sent), out)
	}
	says(t, "up", out, "the Engine could not be read, so nothing is applied: the socket answered garbage", "nothing was done: the Engine's answer could not be read")
	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 4 || len(p.starts()) != 0 {
		t.Fatalf("start: exit %d, starts %v; want 4, none\n%s", code, p.starts(), out)
	}
	dryRun(t, true)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code == 4 || len(p.starts()) != 0 {
		t.Errorf("a dry up: exit %d, starts %v\n%s", code, p.starts(), out)
	}
}

// An up whose plan a round of the fleet's own did part of before its
// Command came up is answered moved, plans again, and hands on what is
// left, which names nothing the plan shown did not: here the round started
// the builder, and the up ends done with nothing more to start.
//
// What it costs when this fails: an up typed beside the fleet's round,
// as after a roster edit the round reads, ends not ready though the fleet
// is as the person asked.
func TestAnUpARoundDidPartOfHandsOnWhatIsLeft(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var p *project
	first := true
	p, door := engined(t, func() {
		if first {
			first = false
			if code := Start(StartOptions{File: p.file, Name: "builder"}); code != 0 {
				t.Errorf("the round's start: exit %d", code)
			}
		}
	})
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(p.starts()) != 1 || len(door.sent) != 3 || !strings.Contains(out, "the fleet moved since this plan") {
		t.Errorf("exit %d, starts %v, %d sent: want 0, the round's one start, and up handed twice beside it\n%s", code, p.starts(), len(door.sent), out)
	}
}

// An up the fleet moved under in a way its plan did not show is refused
// with why, and nothing of the new plan is applied (R1): here an agent was
// added to the roster before the Command came up.
//
// What it costs when this fails: up applies a start the person never saw
// in its plan, or refuses with a bare "ended not ready".
func TestAnUpTheFleetMovedUnderElsewhereIsRefused(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var p *project
	first := true
	p, door := engined(t, func() {
		if first {
			first = false
			editRoster(t, p.file, parkRoster+"\n[[agent]]\nname     = \"e2e\"\nrole     = \"e2e\"\nrepo     = \"me/acme\"\nworktree = \"e2e\"\n")
		}
	})
	p.worktree(t, "e2e")
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code == 0 || len(p.starts()) != 0 || len(door.sent) != 1 || !strings.Contains(out, "the fleet moved since this plan") {
		t.Errorf("exit %d, starts %v, %d sent: want refused, nothing started, handed once, and saying the fleet moved\n%s", code, p.starts(), len(door.sent), out)
	}
}

// editRoster writes body as the roster at file.
func editRoster(t *testing.T, file, body string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
