package state

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A wait the list or the record holds reads waiting only while no tool event
// of its session came after the wait was set: a tool that ran since says the
// wait was answered, or was a subagent's, and the session works. That holds
// with no hook event of the kinds a state is read from (only tool events), a
// hook event that says nothing, and a background session at a prompt, its
// process not the one the table reads. A wait that does not say when it was
// set, a tool event before it or at its moment, and another session's tool
// event leave the wait standing.
//
// What it costs when this fails: status and the view say a person is needed
// while the agent works, and the waiting notices tell the lead so again and
// again (seen 4 Nov: 48 minutes, 102 notices).
func TestAWaitOlderThanTheSessionsLastToolEventIsNotWaiting(t *testing.T) {
	t.Parallel()
	set := time.Date(2026, 11, 4, 3, 20, 31, 0, time.UTC)
	waiting := func(bg bool) *spec.SessionRead {
		r := rec(spec.StatusWaiting)
		r.Record.SessionID, r.Source, r.Record.WaitingFor, r.Record.StatusUpdatedAt = "s1", spec.SourceList, "permission prompt", set.UnixMilli()
		if bg {
			r.Record.Kind, r.Record.Status, r.Record.BgState = "background", "", BgBlocked
		}
		return r
	}
	tools := func(session string, at time.Time) *contract.HookReading {
		return &contract.HookReading{Session: session, Tool: at}
	}
	worked := contract.Derived{State: contract.Working, Source: contract.SourceHook}
	waits := contract.Derived{State: contract.WaitingOnYou, Note: "permission prompt", Source: spec.SourceList}
	untimed := waiting(false)
	untimed.Record.StatusUpdatedAt = 0
	cases := []struct {
		name string
		f    Facts
		want contract.Derived
	}{
		{"no hook read", Facts{Record: waiting(false), Alive: spec.Yes}, waits},
		{"only tool events, one since", Facts{Record: waiting(false), Alive: spec.Yes, Hook: tools("s1", set.Add(time.Second))}, worked},
		{"only tool events, before it", Facts{Record: waiting(false), Alive: spec.Yes, Hook: tools("s1", set.Add(-time.Second))}, waits},
		{"a tool event at its moment", Facts{Record: waiting(false), Alive: spec.Yes, Hook: tools("s1", set)}, waits},
		{"another session's tool event", Facts{Record: waiting(false), Alive: spec.Yes, Hook: tools("s2", set.Add(time.Minute))}, waits},
		{"a wait that does not say when", Facts{Record: untimed, Alive: spec.Yes, Hook: tools("s1", set.Add(time.Minute))}, waits},
		{"a hook event that says nothing, a tool since", Facts{Record: waiting(false), Alive: spec.Yes,
			Hook: &contract.HookReading{Session: "s1", Kind: contract.HookSessionEnd, At: set.Add(-time.Hour), Tool: set.Add(time.Minute)}}, worked},
		{"a background session at a prompt", Facts{Record: waiting(true), Alive: spec.No, HasTurn: spec.Yes}, waits},
		{"a background session at a prompt, a tool since", Facts{Record: waiting(true), Alive: spec.No, HasTurn: spec.Yes, Hook: tools("s1", set.Add(time.Minute))}, worked},
	}
	for _, c := range cases {
		if got := Derive(c.f); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
