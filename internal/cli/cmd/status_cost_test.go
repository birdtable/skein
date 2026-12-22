package cmd

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Status's worker line is read from the rounds the fleet's own worker told
// the Engine, never another fleet's; with the Engine down it says nothing of
// the cost, and an Engine that answers wrong leaves it unread, never 0.
//
// What it costs when this fails: status gives a fleet the cost of another
// fleet's worker, or none at all where it could not read one.
func TestStatusSaysItsOwnWorkersCost(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLooks
	cpu := 50.0
	round := spec.EngineRound{At: time.Now().Add(-time.Second), WallMS: 120, CPUMS: &cpu, AllocBytes: 1 << 20,
		Steps: []spec.EngineRoundStep{{Step: "reading", MS: 90}}}
	run := spec.EngineOwnRun{Processes: []spec.EngineProcess{
		{Role: spec.ProcessEngine, PID: 1},
		{Role: spec.ProcessChild, PID: 2, Fleet: "ops", Rounds: []spec.EngineRound{round, round, round}},
		{Role: spec.ProcessChild, PID: 3, Fleet: "acme", Rounds: []spec.EngineRound{round}},
	}}
	inside := spec.EngineOwnRun{Processes: []spec.EngineProcess{{Role: spec.ProcessEngine, PID: 1}, {Role: spec.ProcessLoop, PID: 1, Fleet: "acme", Rounds: []spec.EngineRound{round}}}}
	const shared = "are the whole Engine's"
	for _, c := range []struct {
		name   string
		l      engineLooks
		line   string
		unread string
	}{
		{"its own", engineLooks{run: run}, "worker 1 round in ", ""},
		{"a loop's inside the Engine", engineLooks{run: inside}, "worker 1 round in ", ""},
		{"down", engineLooks{err: spec.ErrEngineDown}, "", ""},
		{"unread", engineLooks{err: errors.New("no answer in 1 s")}, "", "the worker's cost: no answer in 1 s"},
	} {
		swap(t, &EngineLooks, func(string) spec.EngineLook { return c.l })
		swap(t, &EngineTraces, func(string) spec.EngineTraces {
			return engineLeft{stop: &spec.EngineStop{At: time.Now(), Reason: spec.EngineStopRested, After: "5m0s"}}
		})
		var r StatusReport
		markWorkerCost(t.Context(), "state", "acme", &r)
		if down := errors.Is(c.l.err, spec.ErrEngineDown); strings.Contains(r.Engine, "stopped by itself") != down || c.name == "unread" && r.Engine != "" {
			t.Errorf("%s: the Engine: %q", c.name, r.Engine)
		}
		got := strings.Join(r.CostLine(), "\n")
		if c.line == "" && got != "" || !strings.HasPrefix(got, c.line) || c.line != "" && !strings.Contains(got, "reading 90") {
			t.Errorf("%s: the line %q, want it to begin %q", c.name, got, c.line)
		}
		if strings.Contains(got, shared) != strings.HasPrefix(c.name, "a loop's") {
			t.Errorf("%s: the line %q; only a loop's counts are the Engine's", c.name, got)
		}
		if u := strings.Join(r.Unread, "\n"); u != c.unread {
			t.Errorf("%s: unread %q, want %q", c.name, u, c.unread)
		}
	}
}
