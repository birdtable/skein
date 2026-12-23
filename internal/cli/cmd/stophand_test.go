package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stopRoster is acme with one builder.
const stopRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`

// agentStopDoor answers a stop's ask with asked, and its close with closed:
// done or not, and what the worker said.
func agentStopDoor(asked string, closed func() (spec.EngineApplied, bool)) *fakeDoor {
	return &fakeDoor{applied: func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Args[argStep] == stepAsk {
			return spec.EngineApplied{Actions: []spec.EngineAction{{Action: "asked builder to stand down", Outcome: spec.EngineActionDone, Reason: asked}}}, true
		}
		return closed()
	}}
}

// A stop of one agent through the Engine is two Commands: the worker's
// ask, and once the agent settled, the worker's close, which names the
// session the ask asked. The command waits and reads only: it never
// closes a session, not where the close goes unanswered (not ready, with
// the line that stops it again), and an R3 refusal keeps today's words
// and exit. With no worker it refuses; with the Engine down the command stops it itself, starting none.
//
// What it costs when this fails: a close from the command racing the
// worker's rounds, or a close that lands on a session the stop never
// asked.
func TestAStopAsksAndClosesThroughTheWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the clock
	p := newProject(t, stopRoster)
	dryRun(t, false)
	asked := strings.Join([]string{askedIt, "11111111-1111-4111-8111-111111111110", "n1", "operator"}, "\n")
	closes := func() int {
		n := 0
		for _, c := range p.fake.Calls {
			if strings.HasPrefix(c, "close") {
				n++
			}
		}
		return n
	}
	stop := func(door *fakeDoor) (string, int) {
		swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
		return capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	}
	clean := agentStopDoor(asked, func() (spec.EngineApplied, bool) {
		return spec.EngineApplied{Actions: []spec.EngineAction{{Action: "builder stood down clean, pushed, and is closed", Outcome: spec.EngineActionDone}}}, true
	})
	out, code := stop(clean)
	if code != 0 || len(clean.sent) != 2 || !strings.Contains(out, "stood down clean, pushed, and is closed") {
		t.Fatalf("a clean stop: exit %d, %d sent\n%s", code, len(clean.sent), out)
	}
	if c := clean.sent[1]; c.Command != names.VerbStop || c.Args[argStep] != stepClose || c.Args["asked"] != asked {
		t.Errorf("the close %+v names no session asked", c)
	}
	tick(t)
	out, code = stop(agentStopDoor(asked, func() (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }))
	if code != 4 || !strings.Contains(out, "skein agent stop builder") {
		t.Errorf("an unanswered close: exit %d, want 4 with the line to type\n%s", code, out)
	}
	out, code = stop(agentStopDoor(asked, func() (spec.EngineApplied, bool) {
		return spec.EngineApplied{Code: 5, Actions: []spec.EngineAction{{Action: "builder is left running: 1 changed path not committed (R3)", Outcome: spec.EngineActionRefused, Reason: "left running: 1 changed path not committed (R3)"}}}, true
	}))
	if code != 5 || !strings.Contains(out, "builder   not stopped: unsaved work\n            1 changed path not committed\n") {
		t.Errorf("an R3 refusal: exit %d\n%s", code, out)
	}
	out, code = stop(&fakeDoor{})
	if code != 4 || !strings.Contains(out, "the Engine took nothing, so nothing was done") || strings.Contains(out, "builder is not running") {
		t.Errorf("no worker: exit %d, want a refusal\n%s", code, out)
	}
	out, code = stop(&fakeDoor{applyErr: spec.ErrEngineDown})
	if code != 0 || !strings.Contains(out, "builder is not running") || !strings.Contains(out, "starts no Engine") {
		t.Errorf("no Engine: exit %d, want the command's own stop\n%s", code, out)
	}
	if closes() != 0 {
		t.Errorf("the command closed %d sessions, want none", closes())
	}
}

// The worker's close of a stop names the session its ask asked, and
// refuses where the agent now runs another, as after a fresh start, or
// has not settled since: nothing is closed, and R3's check is read again
// at the close, never taken from the ask.
//
// What it costs when this fails: a stop's close lands on a session started
// after it, over work the stop never asked to save.
func TestTheWorkersCloseIsOnlyTheSessionAsked(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, stopRoster)
	dryRun(t, false)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	do := func(args map[string]string) spec.EngineApplied {
		var got spec.EngineApplied
		capture(t, func() int {
			got = doCommand(context.Background(), p.file, spec.EngineCommand{Fleet: "acme", Command: names.VerbStop, Args: args})
			return 0
		})
		return got
	}
	ask := do(map[string]string{"agent": "builder", argStep: stepAsk})
	words := lastAction(ask).Reason
	if ask.Code != 0 || !strings.HasPrefix(words, askedIt+"\n11111111-1111-4111-8111-111111111110\n") {
		t.Fatalf("the worker's ask: %+v", ask)
	}
	other := strings.Replace(words, "111111111110", "111111111119", 1)
	if got := do(map[string]string{"agent": "builder", argStep: stepClose, "asked": other}); got.Code != 5 || !strings.Contains(lastAction(got).Action, "now runs session 11111111, not 11111111") {
		t.Errorf("a close of another session: %+v", got)
	}
	if got := do(map[string]string{"agent": "builder", argStep: stepClose, "asked": words}); got.Code != 4 || !strings.Contains(lastAction(got).Action, "has not settled since it was asked") {
		t.Errorf("a close before the request was read: %+v", got)
	}
	for _, c := range p.fake.Calls {
		if strings.HasPrefix(c, "close") {
			t.Errorf("the worker closed: %s", c)
		}
	}
}
