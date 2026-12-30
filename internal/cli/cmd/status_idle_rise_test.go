package cmd

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// risingReads is an Engine that reads every agent asked about as rising.
type risingReads struct{ spec.EngineReads }

func (risingReads) Contexts(_ context.Context, q spec.ContextsAsk) ([]spec.ContextReading, error) {
	var out []spec.ContextReading
	for _, a := range q.Agents {
		used := 100_000
		out = append(out, spec.ContextReading{Agent: a.Agent, Context: &used, Rise: &spec.ContextRise{PerMinute: 10_558, Read: true, Share: 70}})
	}
	return out, nil
}

// An idle agent's context has stopped rising: the replies in the window
// still slope, and the line says nothing of it. A working one's says it.
//
// What it costs when this fails: an agent at its prompt reads as six minutes
// from its limit.
func TestAnIdleAgentsContextIsNotSaidToRise(t *testing.T) { //nolint:paralleltest // serial: it sets EngineReads
	was := EngineReads
	t.Cleanup(func() { EngineReads = was })
	EngineReads = func(string) spec.EngineReads { return risingReads{} }
	r := &StatusReport{cands: []contract.Candidate{{Agent: "builder-1", Dir: "one"}, {Agent: "builder-2", Dir: "two"}}}
	r.Agents = []AgentStatus{{Name: "builder-1", State: string(contract.Idle)}, {Name: "builder-2", State: string(contract.Working)}}
	readContexts(t.Context(), &roster.Formation{Project: "acme"}, r, nil, time.Now(), nil)
	idle, working := r.Agents[0], r.Agents[1]
	if idle.Context == nil || idle.ContextRise == nil || idle.ContextRise.PerMinute != 0 {
		t.Errorf("the idle agent reads %v rising %+v, want its use and no rise", idle.Context, idle.ContextRise)
	}
	if working.ContextRise == nil || working.ContextRise.PerMinute != 10_558 {
		t.Errorf("the working agent's rise is %+v, want 10558 a minute", working.ContextRise)
	}
}
