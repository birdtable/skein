package cmd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
	"github.com/birdtable/skein/internal/plan"
)

// noRows is a sender of rows that sends none, as the machine box.
type noRows struct{ agentrows.Sender }

func (*noRows) SentAs() string { return "box" }

func (*noRows) After(context.Context, time.Time, []spec.AgentSight, spec.QueueRound, time.Duration) []error {
	return nil
}

// What it costs when this fails: the Engine's worker holds no start, or
// writes one from a plan it did not apply.
func TestTheWorkersRoundHandsItsStartsToTheHost(t *testing.T) { //nolint:paralleltest // serial: it sets the worker's wiring
	was, wasHold := EngineHostQueue, Engine.Hold
	t.Cleanup(func() { EngineHostQueue, Engine.Hold = was, wasHold })
	EngineHostQueue = func(string) spec.EngineHostQueue { return &heldfake.Queue{} }
	var rounds []spec.HostRound
	Engine.Hold = func(_ context.Context, _ spec.EngineHostQueue, r spec.HostRound) error {
		rounds = append(rounds, r)
		return nil
	}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	c := &crew{Roster: &roster.Formation{Project: "acme"}, Rows: &noRows{}, Now: func() time.Time { return at }}
	after := rowsAfter(t.Context(), &c, anchorsWith(t.Context(), nil))
	p := plan.Plan{Project: "acme", Actions: []plan.Action{{Agent: "hub", Do: plan.Queued, Guard: "memory"}}}
	after("timer", p, errors.New("not applied"))
	after("timer", p, nil)
	if len(rounds) != 1 || rounds[0].Project != "acme" || rounds[0].Machine != "box" || !rounds[0].At.Equal(at) ||
		len(rounds[0].Starts) != 1 || rounds[0].Starts[0].WaitsFor != spec.WaitsForMemory {
		t.Errorf("the Host was handed %+v", rounds)
	}
}
