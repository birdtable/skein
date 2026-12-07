package statusread

// The Engine's word on each agent: its agent_state row, read from
// skein-engine's socket for a fleet on the Engine's list. It sits beside the
// runtime's state, which it never replaces (R5): the row trails a round,
// and says only running, parked or stopped, and when the agent was last
// seen alive.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SourceEngine names the Engine's rows as a source.
const SourceEngine = "engine"

// EngineDeadline is the longest status waits for the Engine's answer: an
// Engine that is stuck leaves status reading as before, said, never hung.
const EngineDeadline = 2 * time.Second

// An EngineRow is an agent's agent_state row as the Engine holds it.
type EngineRow struct {
	State, Machine string
	Since, Seen    time.Time
}

// An EngineReading is what the Engine answered of a fleet: each agent's
// row, by name, or Unread, why it did not answer. Both are empty for a
// fleet not on the Engine's list, which has nothing to read.
type EngineReading struct {
	Rows   map[string]EngineRow
	Unread string
}

// Of is agent's row, nil where the Engine holds none or was not read.
func (e EngineReading) Of(agent string) *EngineRow {
	if row, ok := e.Rows[agent]; ok {
		return &row
	}
	return nil
}

// ReadEngine asks read for the fleet's rows where handed says the fleet is
// on the Engine's list, and waits for its answer EngineDeadline at most.
// An agent with rows on several machines takes the one seen last.
func ReadEngine(ctx context.Context, handed bool, read func(context.Context) ([]spec.AgentState, error)) EngineReading {
	switch {
	case !handed:
		return EngineReading{}
	case read == nil:
		return EngineReading{Unread: "skein-engine did not answer: this skein has no reader of its socket"}
	}
	ctx, cancel := context.WithTimeout(ctx, EngineDeadline)
	defer cancel()
	type answer struct {
		rows []spec.AgentState
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		rows, err := read(ctx)
		got <- answer{rows, err}
	}()
	var a answer
	select {
	case a = <-got:
	case <-ctx.Done():
		a.err = fmt.Errorf("no answer within %s", EngineDeadline)
	}
	if a.err != nil {
		return EngineReading{Unread: "skein-engine did not answer: " + a.err.Error()}
	}
	out := EngineReading{Rows: map[string]EngineRow{}}
	for _, r := range a.rows {
		if had, ok := out.Rows[r.Agent]; ok && !r.Seen.After(had.Seen) {
			continue
		}
		out.Rows[r.Agent] = EngineRow{State: r.State, Machine: r.Machine, Since: r.Since, Seen: r.Seen}
	}
	return out
}
