package statusread

// The Engine's word on each agent: its agent_state row, read from
// skein-engine's socket for a fleet on the Engine's list. It sits beside the
// runtime's state, which it never replaces (R5): the row trails a round,
// and says only running, parked or stopped, and when the agent was last
// seen alive.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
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

// AgentStatesOf is the read of project's rows ReadEngine asks, through the
// reader reads gives for state, nil with no reader wired.
func AgentStatesOf(reads func(state string) spec.EngineReads, state, project string) func(context.Context) ([]spec.AgentState, error) {
	if reads == nil {
		return nil
	}
	return func(ctx context.Context) ([]spec.AgentState, error) { return reads(state).AgentStates(ctx, project) }
}

// ReadEngine asks read for the fleet's rows where handed says the fleet is
// on the Engine's list, and waits for its answer EngineDeadline at most.
// An agent with rows on several machines takes the one seen last.
func ReadEngine(ctx context.Context, handed bool, read func(context.Context) ([]spec.AgentState, error)) EngineReading {
	switch {
	case !handed:
		return EngineReading{}
	case read == nil:
		return EngineReading{Unread: spec.EngineTitle + " did not answer: this skein has no reader of its socket"}
	}
	rows, err := inTime(ctx, read)
	if err != nil {
		return EngineReading{Unread: spec.EngineTitle + " did not answer: " + err.Error()}
	}
	out := EngineReading{Rows: map[string]EngineRow{}}
	for _, r := range rows {
		if had, ok := out.Rows[r.Agent]; ok && !r.Seen.After(had.Seen) {
			continue
		}
		out.Rows[r.Agent] = EngineRow{State: r.State, Machine: r.Machine, Since: r.Since, Seen: r.Seen}
	}
	return out
}

// inTime is read's answer, waited for EngineDeadline at most, though read
// itself never returns.
func inTime[T any](ctx context.Context, read func(context.Context) (T, error)) (T, error) {
	return within(ctx, EngineDeadline, read)
}

// within is inTime with wait for the deadline.
func within[T any](ctx context.Context, wait time.Duration, read func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	type answer struct {
		got T
		err error
	}
	got := make(chan answer, 1)
	go func() {
		var a answer
		err := step.Guard(ctx, func() error {
			a.got, a.err = read(ctx)
			return nil
		})()
		if err != nil {
			a.err = err
		}
		got <- a
	}()
	select {
	case a := <-got:
		return a.got, a.err
	case <-ctx.Done():
		var none T
		return none, fmt.Errorf("no answer within %s", wait)
	}
}

// OnList is whether the fleet project is on the Engine's list, which list
// gives for skein's state folder state. A nil list holds no fleet.
func OnList(ctx context.Context, list func(state string) spec.FleetList, state, project string) (bool, error) {
	if list == nil {
		return false, nil
	}
	listed, err := list(state).Read(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(listed, func(f spec.Fleet) bool { return f.Name == project }), nil
}

// asked is whether skein-engine is asked for project's event rows: it is on
// the Engine's list, or it has a database in skein's state folder state,
// where the Engine keeps the events of a fleet it does not own. A list that
// can't be read puts no fleet on it: the read of the Engine's agent rows says
// so.
func asked(ctx context.Context, list func(state string) spec.FleetList, state, project string) bool {
	if handed, err := OnList(ctx, list, state, project); err == nil && handed {
		return true
	}
	return ledger.HasDatabase(paths.Dirs{State: state}, project)
}
