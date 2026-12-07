package statusread

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Engine is asked only for a fleet on its list. Its rows are each
// agent's, the one seen last where an agent has rows on two machines; an
// Engine that refuses, or that does not answer within EngineDeadline, is
// unread, said with why, and never stops status; a fleet not on the list
// has nothing unread.
//
// What it costs when this fails: status hangs on a stuck Engine, or says
// unread for a fleet never handed to it, or shows another machine's old
// row for an agent.
func TestTheEnginesRowsAreReadOnlyForAFleetOnItsList(t *testing.T) {
	t.Parallel()
	asked := false
	refuse := func(context.Context) ([]spec.AgentState, error) { asked = true; return nil, spec.ErrEngineDown }
	if got := ReadEngine(t.Context(), false, refuse); asked || got.Unread != "" || got.Of("hub") != nil {
		t.Errorf("a fleet not on the list: asked %v, %+v", asked, got)
	}
	if got := ReadEngine(t.Context(), true, nil); !strings.Contains(got.Unread, "skein-engine did not answer") {
		t.Errorf("no reader: %+v", got)
	}
	if got := ReadEngine(t.Context(), true, refuse); !strings.Contains(got.Unread, spec.ErrEngineDown.Error()) {
		t.Errorf("an Engine down: %+v", got)
	}

	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	rows := func(context.Context) ([]spec.AgentState, error) {
		return []spec.AgentState{
			{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning, Since: at, Seen: at.Add(time.Minute)},
			{Project: "acme", Agent: "builder-2", Machine: "old", State: spec.AgentStopped, Since: at, Seen: at},
			{Project: "acme", Agent: "hub", Machine: "box", State: spec.AgentParked, Since: at, Seen: at},
		}, nil
	}
	got := ReadEngine(t.Context(), true, rows)
	if b := got.Of("builder-2"); got.Unread != "" || b == nil || b.Machine != "box" || b.State != spec.AgentRunning || !b.Seen.Equal(at.Add(time.Minute)) {
		t.Errorf("builder-2's row: %+v in %+v", b, got)
	}
	if h := got.Of("hub"); h == nil || h.State != spec.AgentParked || got.Of("lead") != nil {
		t.Errorf("hub's row, and none for lead: %+v", got)
	}
}

// An Engine that takes the call and never answers, not even to its context
// ending, holds status EngineDeadline at most, and is said unread: the
// read here returns only once the test ends, so the answer is the
// deadline's.
//
// What it costs when this fails: a stuck skein-engine hangs every skein
// status on the machine.
func TestAStuckEngineHoldsStatusNoLongerThanItsDeadline(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	defer close(release)
	stuck := func(context.Context) ([]spec.AgentState, error) { <-release; return nil, nil }
	if got := ReadEngine(t.Context(), true, stuck); !strings.Contains(got.Unread, "no answer within "+EngineDeadline.String()) {
		t.Errorf("a stuck Engine: %+v", got)
	}
}

// The Engine's rows add only the events no spool line holds, by id, in time
// order; an Engine that does not answer leaves the lines as they are, said;
// a fleet not on its list asks nothing.
//
// What it costs when this fails: a refusal is counted twice, or one only the
// Engine recorded is not counted at all.
func TestTheEnginesEventRowsAddOnlyWhatNoLineHolds(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	ev := func(id string, minute int) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: at.Add(time.Duration(minute) * time.Minute)}
	}
	lines := []spec.SpoolEvent{ev("a", 0), ev("c", 2)}
	rows := func(context.Context) ([]spec.SpoolEvent, error) {
		return []spec.SpoolEvent{ev("a", 0), ev("b", 1)}, nil
	}
	ids := func(all []spec.SpoolEvent) string {
		var out []string
		for _, e := range all {
			out = append(out, e.ID)
		}
		return strings.Join(out, " ")
	}
	if all, unread := withEventRows(t.Context(), true, lines, rows); ids(all) != "a b c" || unread != "" {
		t.Errorf("merged: %q, unread %q", ids(all), unread)
	}
	down := func(context.Context) ([]spec.SpoolEvent, error) { return nil, spec.ErrEngineDown }
	if all, unread := withEventRows(t.Context(), true, lines, down); ids(all) != "a c" || !strings.Contains(unread, spec.ErrEngineDown.Error()) {
		t.Errorf("an Engine down: %q, unread %q", ids(all), unread)
	}
	if all, unread := withEventRows(t.Context(), false, lines, down); ids(all) != "a c" || unread != "" {
		t.Errorf("not on the list: %q, unread %q", ids(all), unread)
	}
}
