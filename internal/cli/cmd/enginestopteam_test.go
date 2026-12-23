package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's stop through the Engine is one ask, the worker holding and
// asking every agent, then each settled agent's close handed as stop
// NAME's is, naming the session asked: the command keeps the fleet's
// wait, summary and exit. A close the Engine leaves unanswered ends not
// ready with the line that asks again, and nothing is closed from the
// command; with the Engine down the command stops them itself.
//
// What it costs when this fails: stop --all closes sessions from the
// command beside the worker's rounds, or ends done while a close is still
// with the Engine.
func TestAFleetStopAsksOnceAndClosesThroughTheWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the clock
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, false)
	tick(t)
	asked := strings.Join([]string{askedIt, "11111111-1111-4111-8111-111111111110", "n1", "operator"}, "\n")
	door := func(closed func() (spec.EngineApplied, bool)) *fakeDoor {
		return &fakeDoor{applied: func(c spec.EngineCommand) (spec.EngineApplied, bool) {
			if c.Args[argStep] == stepClose {
				return closed()
			}
			return spec.EngineApplied{Actions: []spec.EngineAction{
				{Action: "builder is not running", Outcome: spec.EngineActionDone, Reason: "builder\n" + askGone},
				{Action: "asked hub to stand down", Outcome: spec.EngineActionDone, Reason: "hub\n" + asked},
			}}, true
		}}
	}
	stop := func(d *fakeDoor) (string, int) {
		swap(t, &EngineDoor, func(string) spec.EngineDoor { return d })
		return capture(t, func() int { return Stop(StopOptions{File: p.file, All: true, Wait: settleWait}) })
	}
	clean := door(func() (spec.EngineApplied, bool) {
		return spec.EngineApplied{Actions: []spec.EngineAction{{Action: "hub stood down clean, pushed, and is closed", Outcome: spec.EngineActionDone, Reason: closeStood}}}, true
	})
	out, code := stop(clean)
	if code != 0 || len(clean.sent) != 2 || !strings.Contains(out, "1 stood down clean, 0 refused, 1 not running") {
		t.Fatalf("a clean fleet stop: exit %d, %d sent\n%s", code, len(clean.sent), out)
	}
	if ask, cl := clean.sent[0], clean.sent[1]; ask.Command != names.VerbStop || ask.Args[argAgents] != "builder,hub" || ask.Args["by"] != names.VerbStop+" --all" ||
		cl.Args[argStep] != stepClose || cl.Args["agent"] != "hub" || cl.Args["asked"] != asked {
		t.Errorf("sent the ask %+v and the close %+v", ask.Args, cl.Args)
	}
	out, code = stop(door(func() (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }))
	if code != 4 || !strings.Contains(out, "the Engine took its close and has not said it is done") || !strings.Contains(out, "skein fleet stop --apply") {
		t.Errorf("an unanswered close: exit %d, want 4 with the line to type\n%s", code, out)
	}
	out, code = stop(door(func() (spec.EngineApplied, bool) {
		return spec.EngineApplied{Code: 5, Actions: []spec.EngineAction{{Action: "hub is left running: 1 changed path not committed (R3)", Outcome: spec.EngineActionRefused, Reason: "left running: 1 changed path not committed (R3)"}}}, true
	}))
	if code != 5 || !strings.Contains(out, "hub  left running: 1 changed path not committed (R3)") {
		t.Errorf("an R3 refusal: exit %d\n%s", code, out)
	}
	out, code = stop(&fakeDoor{})
	if code != 4 || !strings.Contains(out, "the Engine took nothing, so nothing was done") || strings.Contains(out, "not running") {
		t.Errorf("no worker: exit %d, want a refusal\n%s", code, out)
	}
	out, code = stop(&fakeDoor{applyErr: spec.ErrEngineDown})
	if code != 0 || !strings.Contains(out, "0 stood down clean, 0 refused, 2 not running") || !strings.Contains(out, "starts no Engine") {
		t.Errorf("no Engine: exit %d, want the command's own stop\n%s", code, out)
	}
	for _, c := range p.fake.Calls {
		if strings.HasPrefix(c, "close") {
			t.Errorf("the command closed: %s", c)
		}
	}
}

// The worker's ask of a fleet's stop holds and asks each agent, one action
// each, its reason the agent's name and what came of it: asked, with the
// session and nonce its close names, or not running.
//
// What it costs when this fails: the command closes the wrong agent's
// session, or waits on an agent nobody asked.
func TestTheWorkersFleetAskSaysEachAgent(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, false)
	p.worktree(t, "hub")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"hub": "idle"})
	var got spec.EngineApplied
	capture(t, func() int {
		got = doCommand(context.Background(), p.file, spec.EngineCommand{Fleet: "acme", Command: names.VerbStop,
			Args: map[string]string{argStep: stepAsk, argAgents: "builder,hub", "by": names.VerbStop + " --all"}})
		return 0
	})
	reasons := map[string]string{}
	for _, x := range got.Actions {
		name, rest, _ := strings.Cut(x.Reason, "\n")
		reasons[name] = rest
	}
	if got.Code != 0 || reasons["builder"] != askGone || !strings.HasPrefix(reasons["hub"], askedIt+"\n11111111-1111-4111-8111-111111111110\n") {
		t.Errorf("the worker's fleet ask: %+v", got)
	}
}
