package statusread

// The Engine's word on each agent: its agent_state row, read from
// skein-engine's socket for a fleet on the Engine's list. It sits beside the
// runtime's state, which it never replaces (R5): the row trails a round,
// and says only running, parked or stopped, and when the agent was last
// seen alive.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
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
	rows, err := inTime(ctx, read)
	if err != nil {
		return EngineReading{Unread: "skein-engine did not answer: " + err.Error()}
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
		v, err := read(ctx)
		got <- answer{v, err}
	}()
	select {
	case a := <-got:
		return a.got, a.err
	case <-ctx.Done():
		var none T
		return none, fmt.Errorf("no answer within %s", wait)
	}
}

// GuardRows is where a fleet's guard decisions in skein-engine's rows are
// read from: those of Project, where it has rows to ask for (asked), through
// the reader Reads gives for skein's state folder State. With no Reads, the
// rows add nothing.
type GuardRows struct {
	State, Project string
	List           func(state string) spec.FleetList
	Reads          func(state string) spec.EngineReads
}

// With is lines, the spool's events from from to to, with the guard
// decisions only the Engine's rows hold, and why it did not answer, "" when
// it did or the fleet has none to ask for.
func (g GuardRows) With(ctx context.Context, from, to time.Time, lines []spec.SpoolEvent) (all []spec.SpoolEvent, unread string) {
	if g.Reads == nil {
		return lines, ""
	}
	return withEventRows(ctx, asked(g.List, g.State, g.Project), lines, func(ctx context.Context) ([]spec.SpoolEvent, error) {
		return g.Reads(g.State).EventsOfKind(ctx, g.Project, spool.GuardDecision, from, to)
	})
}

// In is With for a count that says nothing of an Engine that did not
// answer, bound to ctx.
func (g GuardRows) In(ctx context.Context) func(from, to time.Time, lines []spec.SpoolEvent) []spec.SpoolEvent {
	return func(from, to time.Time, lines []spec.SpoolEvent) []spec.SpoolEvent {
		all, _ := g.With(ctx, from, to, lines)
		return all
	}
}

// Between is the spool's events of Project from from to to, in d, with what
// With adds to them, and what it could not read. err is the spool's.
func (g GuardRows) Between(ctx context.Context, d paths.Dirs, from, to time.Time) (ev spool.Read, unread []string, err error) {
	ev, err = spool.Between(d, g.Project, from, to)
	all, why := g.With(ctx, from, to, ev.Events)
	if why != "" {
		unread = []string{why + "; refusals are counted from the spool alone"}
	}
	ev.Events = all
	return ev, unread, err
}

// OnList is whether the fleet project is on the Engine's list, which list
// gives for skein's state folder state. A nil list holds no fleet.
func OnList(list func(state string) spec.FleetList, state, project string) (bool, error) {
	if list == nil {
		return false, nil
	}
	listed, err := list(state).Read()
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
func asked(list func(state string) spec.FleetList, state, project string) bool {
	if handed, err := OnList(list, state, project); err == nil && handed {
		return true
	}
	if state == "" {
		return false
	}
	db, err := paths.Dirs{State: state}.FleetDatabase(project)
	if err != nil {
		return false
	}
	_, err = os.Stat(db)
	return err == nil
}

// withEventRows is lines, the spool's events, with those of the Engine's
// rows no line holds, by id, oldest first. While the spool has every event
// a row has, the rows add none; where only a row has one, it is counted
// once. handed is whether the Engine is asked at all; unread says
// why the Engine did not answer, and the lines are then all there is.
func withEventRows(ctx context.Context, handed bool, lines []spec.SpoolEvent, read func(context.Context) ([]spec.SpoolEvent, error)) (all []spec.SpoolEvent, unread string) {
	return withEventRowsIn(ctx, EngineDeadline, handed, lines, read)
}

// withEventRowsIn is withEventRows waiting wait at most for the rows.
func withEventRowsIn(ctx context.Context, wait time.Duration, handed bool, lines []spec.SpoolEvent, read func(context.Context) ([]spec.SpoolEvent, error)) (all []spec.SpoolEvent, unread string) {
	if !handed || read == nil {
		return lines, ""
	}
	rows, err := within(ctx, wait, read)
	if err != nil {
		return lines, "skein-engine's event rows: " + err.Error()
	}
	held := make(map[string]bool, len(lines))
	for _, e := range lines {
		held[e.ID] = true
	}
	all = slices.Clone(lines)
	for _, e := range rows {
		if !held[e.ID] {
			all = append(all, e)
		}
	}
	slices.SortStableFunc(all, func(a, b spec.SpoolEvent) int { return a.TS.Compare(b.TS) })
	return all, ""
}
