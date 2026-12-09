package report

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A question the ask guard let through to wait for a person is timed from
// its guard.decision line to its tool call's end, tool.after or
// tool.failed, and summed per phase and config version; one with no end in
// the span is counted and its minutes unread, never 0. A refusal, a
// recorded question, another guard's allow and a line with no tool call are
// no wait.
//
// What it costs when this fails: the operator cannot see that the night
// sat six minutes on one question, or a phase change that should have ended the
// waits shows none because an unended wait was read as 0.
func TestTheReportCountsTheMinutesASessionSatBlockedOnAPerson(t *testing.T) {
	t.Parallel()
	allow := func(h, m int, phase, conf, use string) spec.SpoolEvent {
		return spec.SpoolEvent{TS: at(h, m), Agent: "hub", Kind: spec.SpoolGuardDecision, ConfigVer: conf,
			Data: map[string]any{"guard": "ask", "decision": "allow", "phase": phase, "use_id": use}}
	}
	end := func(h, m int, kind, use string) spec.SpoolEvent {
		return spec.SpoolEvent{TS: at(h, m), Agent: "hub", Kind: kind, Data: map[string]any{"use_id": use}}
	}
	other := func(guard, decision, use string) spec.SpoolEvent {
		return spec.SpoolEvent{TS: at(1, 0), Agent: "hub", Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": guard, "decision": decision, "use_id": use}}
	}
	r := Build(Inputs{Project: "acme", Since: at(0, 0), Now: at(7, 0), Events: spec.SpoolRead{Events: []spec.SpoolEvent{
		allow(1, 0, "night", "v1", "u1"), end(1, 6, spec.SpoolToolAfter, "u1"),
		allow(2, 0, "night", "v1", "u2"), end(2, 4, spec.SpoolToolFailed, "u2"),
		allow(3, 0, "night", "v1", "u3"),
		allow(4, 0, "night", "v2", "u4"), end(4, 10, spec.SpoolToolAfter, "u4"),
		other("ask", "deny", "u5"), end(5, 0, spec.SpoolToolAfter, "u5"),
		other("ask", "record", "u6"), other("gate", "allow", "u7"),
		allow(5, 0, "night", "v2", ""),
	}}})
	want := []Blocked{{Phase: "night", Config: "v1", Questions: 3, Minutes: 10, Unread: 1}, {Phase: "night", Config: "v2", Questions: 1, Minutes: 10}}
	if len(r.Blocked) != len(want) || r.Blocked[0] != want[0] || r.Blocked[1] != want[1] {
		t.Fatalf("blocked = %+v, want %+v", r.Blocked, want)
	}
	md := Markdown(r)
	for _, line := range []string{"## Blocked on a person", "- phase night, config v1: 3 questions, 10 min, 1 with no end yet, unread", "- phase night, config v2: 1 question, 10 min\n"} {
		if !strings.Contains(md, line) {
			t.Errorf("the report has no %q:\n%s", line, md)
		}
	}
	if r := Build(Inputs{Project: "acme", Since: at(0, 0), Now: at(7, 0)}); r.Blocked == nil || len(r.Blocked) != 0 {
		t.Errorf("a night with no wait: %+v, want an empty list", r.Blocked)
	}
}
