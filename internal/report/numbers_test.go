package report

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// in is a session's event at t: e's, with the session named.
func in(t time.Time, agent, session, kind string, data map[string]any) spec.SpoolEvent {
	ev := e(t, agent, kind, data)
	ev.Session = session
	return ev
}

// numbersOf is the night in numbers over agents and events, with the
// roster's flags at 2 restarts and 2 failed turns.
func numbersOf(agents []Agent, events ...spec.SpoolEvent) Report {
	return Build(Inputs{Project: "acme", Since: since, Now: now, Agents: agents, Events: spec.SpoolRead{Events: events},
		Flags: func() (int, int) { return 2, 2 }})
}

func ints(c Counts) []*int { return []*int{c.Restarts, c.LimitsHit, c.FailedTurns, c.RuntimeMinutes} }

// The night in numbers counts each agent's restarts, the turns that failed
// at the limit and the others, and the minutes its sessions ran in the
// span, and the fleet's sums; a count at the roster's flag is flagged.
//
// What it costs when this fails: a restarting or failing agent reads as a
// quiet night, and the operator learns of it from the bill.
func TestTheNightInNumbersCountsEachAgentAndTheFleet(t *testing.T) {
	t.Parallel()
	r := numbersOf([]Agent{{Name: "hub", State: contract.Idle}, {Name: "builder-2", State: contract.Working}},
		// hub: three starts, a compact between, so two restarts; two
		// sessions that ended, 60 and 90 minutes.
		in(at(0, 0), "hub", "s1", spec.SpoolSessionStart, map[string]any{"source": "startup"}),
		in(at(0, 30), "hub", "s1", spec.SpoolSessionStart, map[string]any{"source": "compact"}),
		in(at(0, 40), "hub", "s1", spec.SpoolTurnError, map[string]any{"error": RateLimit}),
		in(at(1, 0), "hub", "s1", spec.SpoolSessionEnd, nil),
		in(at(2, 0), "hub", "s2", spec.SpoolSessionStart, map[string]any{"source": "resume"}),
		in(at(2, 10), "hub", "s2", spec.SpoolTurnError, map[string]any{"error": "server_error"}),
		in(at(2, 20), "hub", "s2", spec.SpoolTurnError, map[string]any{"error": "server_error"}),
		in(at(3, 30), "hub", "s2", spec.SpoolSessionEnd, nil),
		in(at(4, 0), "hub", "s3", spec.SpoolSessionStart, map[string]any{"source": "startup"}),
		in(at(4, 30), "hub", "s3", spec.SpoolSessionEnd, nil),
		// builder-2: running since before the span, its session's events
		// only: it ran the whole span.
		in(at(5, 0), "builder-2", "s9", spec.SpoolTurnStart, nil),
	)
	want := map[string][]int{
		"hub":       {2, 1, 2, 60 + 90 + 30},
		"builder-2": {0, 0, 0, int(now.Sub(since) / time.Minute)},
	}
	for _, a := range r.Numbers.Agents {
		var got []int
		for _, n := range ints(a.Counts) {
			if n == nil {
				t.Fatalf("%s: a count is unread: %+v", a.Agent, a.Counts)
			}
			got = append(got, *n)
		}
		if !slices.Equal(got, want[a.Agent]) {
			t.Errorf("%s counts %v, want %v", a.Agent, got, want[a.Agent])
		}
	}
	fleet := []int{2, 1, 2, 180 + int(now.Sub(since)/time.Minute)}
	for i, n := range ints(r.Numbers.Fleet) {
		if n == nil || *n != fleet[i] {
			t.Errorf("the fleet's count %d is %v, want %d", i, n, fleet[i])
		}
	}
	if hub := r.Numbers.Agents[0]; len(hub.Flagged) != 2 || len(r.Numbers.Agents[1].Flagged) != 0 {
		t.Errorf("flagged %v and %v, want hub's restarts and failed turns alone", hub.Flagged, r.Numbers.Agents[1].Flagged)
	}
	md := Markdown(r)
	for _, w := range []string{"## The night in numbers", "| hub | 2 | 1 | 2 | 3h00m |", "- hub: 2 restarts, the flag is 2", "- hub: 2 failed turns, the flag is 2"} {
		if !strings.Contains(md, w) {
			t.Errorf("lacks %q:\n%s", w, md)
		}
	}
}

// With the span's events unread, every count is unread, the agents' and
// the fleet's, and the section says so: never 0, and nothing flagged.
//
// What it costs when this fails: a stopped Engine reads as a night where
// nothing restarted and nothing failed.
func TestTheNightInNumbersIsUnreadWithoutTheEvents(t *testing.T) {
	t.Parallel()
	for name, read := range map[string]spec.SpoolRead{
		"not read":     {},
		"read in part": {Unread: []string{"skein-engine's events: from 03:00, not read"}},
	} {
		in := Inputs{Project: "acme", Since: since, Now: now, Agents: []Agent{{Name: "hub", State: contract.Idle}}, Events: read, Flags: func() (int, int) { return 1, 1 }}
		if name == "not read" {
			in.EventsErr = "skein-engine did not answer"
		}
		r := Build(in)
		for _, c := range []Counts{r.Numbers.Agents[0].Counts, r.Numbers.Fleet} {
			for _, n := range ints(c) {
				if n != nil {
					t.Errorf("%s: a count is %d, want unread: %+v", name, *n, c)
				}
			}
		}
		if len(r.Numbers.Agents[0].Flagged) != 0 {
			t.Errorf("%s: flagged %v", name, r.Numbers.Agents[0].Flagged)
		}
		if md := Markdown(r); !strings.Contains(md, "| hub | unread | unread | unread | unread |") || !strings.Contains(md, "| fleet | unread | unread | unread | unread |") {
			t.Errorf("%s: the section does not say unread:\n%s", name, md)
		}
	}
}

// A session whose end the events do not hold runs still only when it is the
// agent's latest and the agent runs: otherwise its runtime, and the
// fleet's, is unread.
//
// What it costs when this fails: an agent whose end event was lost reads
// as having run until the report, or not at all.
func TestARuntimeWithNoEndIsUnreadUnlessItsSessionRuns(t *testing.T) {
	t.Parallel()
	start := in(at(6, 0), "hub", "s1", spec.SpoolSessionStart, map[string]any{"source": "startup"})
	if n := numbersOf([]Agent{{Name: "hub", State: contract.Working}}, start).Numbers.Agents[0].RuntimeMinutes; n == nil || *n != 90 {
		t.Errorf("a running session's runtime is %v, want 90", n)
	}
	r := numbersOf([]Agent{{Name: "hub", State: contract.Exited}}, start)
	if n := r.Numbers.Agents[0].RuntimeMinutes; n != nil {
		t.Errorf("a stopped agent's session with no end ran %d, want unread", *n)
	}
	if r.Numbers.Fleet.RuntimeMinutes != nil || r.Numbers.Fleet.Restarts == nil {
		t.Errorf("the fleet's runtime is %v, want unread with the other counts read: %+v", r.Numbers.Fleet.RuntimeMinutes, r.Numbers.Fleet)
	}
	if n := numbersOf([]Agent{{Name: "hub", State: contract.Exited}}).Numbers.Agents[0].RuntimeMinutes; n == nil || *n != 0 {
		t.Errorf("a stopped agent with no session ran %v, want 0", n)
	}
}
