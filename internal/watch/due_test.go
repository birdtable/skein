package watch

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each finding on a clock comes due at the time Assess first finds it,
// named: a wait on a person at wait_after past its attention event, a held
// note at held_after past the oldest, a failed turn's continue at
// turn_retry_gap, a limited turn's continue at its reset and resume_after,
// a stall at stall_after: what Assess finds changes at that time. One
// already due, or with no time, comes due at none.
//
// What it costs when this fails: the worker's rounds move on events, and
// each of these is a time passing with none: the operator, the sender or
// the agent itself hears at the next safety round, or never where it is off.
func TestEachFindingOnAClockComesDueAtItsTime(t *testing.T) {
	t.Parallel()
	failed := ev(1, spec.SpoolTurnError, map[string]any{"error": "server_error", "why": "server_error"})
	limit := ev(1, spec.SpoolTurnError, map[string]any{"error": contract.TurnLimit, "why": contract.TurnLimit})
	waiting, held, idle, limited := builder, builder, builder, builder
	waiting.State, waiting.Note = contract.WaitingOnYou, "permission prompt"
	held.State, held.Held, held.HeldSince = contract.Idle, 1, t0.Add(time.Minute)
	idle.State = contract.Idle
	limited.State, limited.Note, limited.LimitUntil = contract.Idle, "limit, until 05:00Z", t0.Add(3*time.Hour)
	for _, c := range []struct {
		name   string
		a      Agent
		events []spec.SpoolEvent
		at     time.Time
		why    string
	}{
		{"a wait on a person", waiting, []spec.SpoolEvent{ev(3, spec.SpoolAttention, map[string]any{"why": "permission"})}, t0.Add(13 * time.Minute), "has waited on a person for wait_after"},
		{"a held note", held, []spec.SpoolEvent{ev(0, spec.SpoolTurnEnd, nil)}, t0.Add(6 * time.Minute), "has held a note for held_after"},
		{"a failed turn", idle, []spec.SpoolEvent{ev(0, spec.SpoolTurnStart, nil), failed}, t0.Add(3 * time.Minute), "reaches turn_retry_gap after a failed turn"},
		{"a limited turn", limited, []spec.SpoolEvent{ev(0, spec.SpoolTurnStart, nil), limit}, t0.Add(3*time.Hour + 5*time.Minute), "reaches its limit's reset and resume_after"},
		{"a stall", idle, []spec.SpoolEvent{ev(0, spec.SpoolTurnEnd, nil), ev(2, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"})}, t0.Add(17 * time.Minute), "reaches stall_after with no event"},
	} {
		at, why := firstDue(c.a, c.events, t0.Add(2*time.Minute), Defaults)
		if !at.Equal(c.at) || why != c.why {
			t.Errorf("%s: due %s %q, want %s %q", c.name, at, why, c.at, c.why)
		}
		before, then := Assess(c.a, c.events, c.at.Add(-time.Second), Defaults), Assess(c.a, c.events, c.at, Defaults)
		if sameFindings(before, then) {
			t.Errorf("%s: what Assess finds does not change at its time: %+v", c.name, then)
		}
		if at, _ := firstDue(c.a, c.events, c.at, Defaults); !at.IsZero() {
			t.Errorf("%s: due again at %s once its time has come", c.name, at)
		}
	}
	if at, _ := firstDue(idle, []spec.SpoolEvent{ev(0, spec.SpoolTurnEnd, nil)}, t0.Add(2*time.Minute), Defaults); !at.IsZero() {
		t.Errorf("an idle agent with nothing on a clock comes due at %s", at)
	}
}

// firstDue is the first of a's Clocks and why, without its name: zero where
// none waits on a time after now.
func firstDue(a Agent, events []spec.SpoolEvent, now time.Time, th Thresholds) (time.Time, string) {
	clocks := Clocks(a, events, now, th)
	if len(clocks) == 0 {
		return time.Time{}, ""
	}
	first := slices.MinFunc(clocks, func(a, b spec.Clocked) int { return a.At.Compare(b.At) })
	return first.At, strings.TrimPrefix(first.Why, a.Name+" ")
}

// sameFindings is whether a and b are the same findings, each kind told to
// the same people.
func sameFindings(a, b []Finding) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Operator != b[i].Operator {
			return false
		}
	}
	return true
}
