package cmd

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// handFleet is acme's crew for a hand-off, its state folder the test's,
// and the plan a start of hub would apply.
func handFleet(t *testing.T) (*crew, plan.Plan) {
	t.Helper()
	fl := &crew{}
	fl.Dirs = paths.Dirs{State: isolate.TempDir(t)}
	fl.Roster = &formation.Formation{Project: "acme"}
	return fl, plan.Plan{Project: "acme", Actions: []plan.Action{{Agent: "hub", Do: plan.Start}}}
}

// handOff is what the command ends on, handing keep for caller through
// door, and how many times it applied its own round.
func handOff(t *testing.T, door *fakeDoor, caller string) (int, int, string) {
	t.Helper()
	fl, keep := handFleet(t)
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	own := 0
	out, code := capture(t, func() int {
		c := spec.EngineCommand{Command: names.Start, Args: map[string]string{"agent": "hub"}, Caller: caller}
		return handAs(t.Context(), fl, c, keep, func() int { own++; return 0 })
	})
	return code, own, out
}

// tick is a clock for t that moves on by 20 s at each read.
func tick(t *testing.T) {
	t.Helper()
	const step = 20 * time.Second
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	swap(t, &fleetNow, func() time.Time { now = now.Add(step); return now })
}

// The Command a command hands on carries who ran it, the agent its
// caller argument names or "" for a person, with the digest of the plan
// it was shown and the roster it planned from; the command applies
// nothing of its own.
//
// What it costs when this fails: the worker applies an agent's command as
// a person's, past the checks on who asks.
func TestTheCommandSendsItsCaller(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	_, keep := handFleet(t)
	for _, caller := range []string{"", "builder-2"} {
		door := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
		code, own, _ := handOff(t, door, caller)
		if code != 0 || own != 0 || len(door.sent) != 1 {
			t.Fatalf("%q: ended %d, %d own rounds, %d sent", caller, code, own, len(door.sent))
		}
		c := door.sent[0]
		if c.Caller != caller || c.Fleet != "acme" || c.Command != names.Start || c.Plan != enginecmd.Digest(keep) || c.File == "" {
			t.Errorf("%q: sent %+v", caller, c)
		}
	}
}

// A Command the Engine took and never said was done ends not ready, by
// its bound (one line says, once, that the worker applies it past the
// round's bound), and the command applies nothing of its own: nor
// where the Engine's answer failed after the Command was sent. The
// control: the Engine answers done, and the command ends 0.
//
// What it costs when this fails: run <kind> starts a second instance
// beside the worker's, or a person is told it is done when it is not.
func TestAnApplyTheEngineNeverAnswersIsNotReady(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the clock
	tick(t)
	for name, door := range map[string]*fakeDoor{
		"never answered":  {applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }},
		"sent then error": {applyErr: errors.New("skein-engine's socket: read: connection reset by peer")},
	} {
		code, own, out := handOff(t, door, "")
		if code != 4 || own != 0 || len(door.sent) != 1 {
			t.Errorf("%s: ended %d, %d own rounds, %d sent: %s", name, code, own, len(door.sent), out)
		}
		says(t, name, out, "the Engine took this and has not said it is done")
		if applying := strings.Count(out, "the Engine's worker is applying this"); applying != map[bool]int{true: 1, false: 0}[door.applyErr == nil] {
			t.Errorf("%s: said it applies %d times: %s", name, applying, out)
		}
	}
	done := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) {
		return spec.EngineApplied{Actions: []spec.EngineAction{{Action: "started hub", Outcome: spec.EngineActionDone}}}, true
	}}
	if code, own, out := handOff(t, done, ""); code != 0 || own != 0 {
		t.Errorf("the control, done: ended %d, %d own rounds: %s", code, own, out)
	}
}

// Where the Engine takes nothing, no worker or a worker that declines,
// the command applies its own round, said in one line; a refusal the
// worker made comes back with its reason and its code.
//
// What it costs when this fails: a start that waits on an Engine that
// will never apply it, or a refusal read as done.
func TestTheCommandAppliesItsOwnRoundOnlyWhereTheEngineTookNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	code, own, out := handOff(t, &fakeDoor{}, "")
	if code != 0 || own != 1 {
		t.Errorf("no worker: ended %d, %d own rounds", code, own)
	}
	says(t, "no worker", out, "runs no worker for acme, so this command applies its own round")
	code, own, out = handOff(t, &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) {
		return spec.EngineApplied{Declined: "the command names Claude's home \"/box/c2\""}, true
	}}, "")
	if code != 0 || own != 1 {
		t.Errorf("declined: ended %d, %d own rounds", code, own)
	}
	says(t, "declined", out, "took nothing", "/box/c2", "applies its own round")
	code, own, out = handOff(t, &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) {
		return spec.EngineApplied{Code: 5, Actions: []spec.EngineAction{{Action: "refused hub", Outcome: spec.EngineActionRefused, Reason: "the cap"}}}, true
	}}, "")
	if code != 5 || own != 0 {
		t.Errorf("refused: ended %d, %d own rounds", code, own)
	}
	says(t, "refused", out, "refused hub: the cap")
	door := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
	fl, keep := handFleet(t)
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	own = 0
	if handAs(t.Context(), fl, spec.EngineCommand{Command: names.Start, Args: startArgs(StartOptions{Name: "hub", JSON: true})}, keep, func() int { own++; return 0 }); own != 1 || len(door.sent) != 0 {
		t.Errorf("a JSON start: %d own rounds, %d sent, want its own round and nothing sent", own, len(door.sent))
	}
}

// An agent's --past-limit, applied by the Engine's worker, is refused as
// it is on the agent's own command, by the agent's name: the worker
// applies as its caller, not as itself, and is itself again after.
//
// What it costs when this fails: an agent lifts the account limit for
// itself by asking through the Engine.
func TestAnAgentsPastLimitIsRefusedThroughTheEngine(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	var got spec.EngineApplied
	out, _ := capture(t, func() int {
		got = doCommand(t.Context(), "", spec.EngineCommand{Fleet: "acme", Command: names.Start, Caller: "builder-2", Plan: "d",
			Args: map[string]string{"agent": "hub", "past-limit": "true"}})
		return 0
	})
	if got.Code != 5 {
		t.Errorf("an agent's --past-limit through the Engine: %+v, want refused, 5", got)
	}
	says(t, "the refusal", out, "--past-limit is a person's to give, and builder-2 is an agent")
	if agentEnv() != "" {
		t.Errorf("after the Command the worker is %q, want itself", agentEnv())
	}
}
