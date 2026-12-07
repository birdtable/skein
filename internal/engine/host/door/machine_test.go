package door

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A person's stop of a plan that still holds is done, and the engine ends
// only once the answer is taken; an agent's is refused, and one made of
// other fleets is not done and answers the fleets, and neither ends it.
//
// What it costs when this fails: an agent stops the Engine under every
// fleet on the machine, or the command that stopped it never hears so.
func TestTheStopCommand(t *testing.T) {
	t.Parallel()
	owned := []spec.EngineFleet{{Name: "acme"}}
	for name, tc := range map[string]struct {
		caller, plan, outcome string
		code                  int
		replan                []string
		ends                  bool
	}{
		"a person": {plan: spec.EngineMachinePlan(owned), outcome: spec.EngineActionDone, ends: true},
		"an agent": {caller: "hub", plan: spec.EngineMachinePlan(owned), outcome: spec.EngineActionRefused,
			code: ending.Code(ending.Refused)},
		"other fleets": {plan: spec.EngineMachinePlan(nil), outcome: spec.EngineActionRefused,
			code: ending.Code(ending.NotReady), replan: []string{"acme"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ended := make(chan struct{}, 1)
			c := newCommands(time.Now)
			c.stop, c.exitIn = func() { ended <- struct{}{} }, time.Hour
			k := &keeper{}
			if _, err := k.Own("acme", "/w/acme/skein.toml"); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			commandRoutes(mux, k, c)
			s := httptest.NewServer(mux)
			t.Cleanup(s.Close)
			var q spec.EngineQueued
			m := spec.EngineCommand{Contract: spec.ContractVersion, Command: spec.EngineCommandStop, Plan: tc.plan, Caller: tc.caller}
			if code := served(t, s, http.MethodPost, ApplyPath, m, &q); code != http.StatusOK {
				t.Fatalf("the stop: %d", code)
			}
			if len(ended) != 0 {
				t.Fatal("the engine ended before the answer was taken")
			}
			var a spec.EngineApplied
			if code := served(t, s, http.MethodGet, AppliedPath+"/"+q.ID, nil, &a); code != http.StatusOK {
				t.Fatalf("the answer: %d", code)
			}
			if len(a.Actions) != 1 || a.Actions[0].Outcome != tc.outcome || a.Code != tc.code || !slices.Equal(a.Replan, tc.replan) {
				t.Errorf("answered %+v", a)
			}
			if tc.ends {
				<-ended
			} else if len(ended) != 0 {
				t.Error("the engine ended on a stop it did not do")
			}
		})
	}
}

// A stop whose answer nobody takes still ends the engine.
//
// What it costs when this fails: a command cut short after its stop leaves
// the Engine running, though it took the stop.
func TestAStopNobodyReadsStillEnds(t *testing.T) {
	t.Parallel()
	ended := make(chan struct{})
	c := newCommands(time.Now)
	c.stop, c.exitIn = func() { close(ended) }, time.Millisecond
	m := spec.EngineCommand{Command: spec.EngineCommandStop, Plan: spec.EngineMachinePlan(nil)}
	if _, err := c.takeMachine(m, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the engine did not end")
	}
}
