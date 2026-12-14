package watch

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// whole is events split by agent in one pass, as a round split them before
// the split was kept.
func whole(events []spec.SpoolEvent) map[string][]spec.SpoolEvent {
	out := map[string][]spec.SpoolEvent{}
	for _, e := range events {
		out[e.Agent] = append(out[e.Agent], e)
	}
	return out
}

func idsOf(by map[string][]spec.SpoolEvent) map[string]string {
	out := map[string]string{}
	for agent, rows := range by {
		for _, e := range rows {
			out[agent] += e.ID + " "
		}
	}
	return out
}

// A kept split answers what a whole split of the same window answers, round
// after round: as rows land, as rows pass the window's edge, when a row
// lands behind the last one split or one is deleted, for a window that no
// longer holds the last row split, and for one that is empty.
//
// What it costs when this fails: the Engine's worker judges an agent on
// events that are not its own, missing a recorded question or a stall, or
// every round scans every agent's events once for each agent again.
func TestAKeptSplitAnswersWhatAWholeSplitAnswers(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	var rows []spec.SpoolEvent
	n := 0
	add := func(k int) {
		for range k {
			rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%04d", n), TS: t0.Add(time.Duration(n) * time.Second), Agent: fmt.Sprintf("builder-%d", n%3)})
			n++
		}
	}
	var s ByAgent
	round := func(name string, window []spec.SpoolEvent) {
		t.Helper()
		got, want := idsOf(s.Of(window)), idsOf(whole(window))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the kept split is %v, a whole split %v", name, got, want)
		}
	}
	add(20)
	round("a first split", rows)
	add(4)
	round("rows landed", rows)
	rows = rows[7:]
	add(2)
	round("rows past the edge", rows)
	late := slices.Clone(rows)
	late = slices.Insert(late, 5, spec.SpoolEvent{ID: "r0012x", TS: late[4].TS, Agent: "builder-9"})
	round("a row landed behind the last one", late)
	round("back to the window without it", rows)
	round("a row deleted", slices.Delete(slices.Clone(rows), 3, 4))
	round("the window again", rows)
	round("a window without the last row split", rows[:5])
	round("an empty window", nil)
	round("the window once more", rows)
}

// A split hands each agent's rows cut to their length: a reader that appends
// to them leaves the next round's split as it was.
func TestASplitsRowsTakeNoAppend(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	rows := []spec.SpoolEvent{{ID: "a", TS: t0, Agent: "hub"}, {ID: "b", TS: t0.Add(time.Second), Agent: "hub"}}
	var s ByAgent
	got := s.Of(rows)["hub"]
	_ = append(got, spec.SpoolEvent{ID: "x", Agent: "hub"})
	rows = append(rows, spec.SpoolEvent{ID: "c", TS: t0.Add(2 * time.Second), Agent: "hub"})
	if ids := idsOf(s.Of(rows))["hub"]; ids != "a b c " {
		t.Errorf("after a reader's append the split is %q, want a b c", ids)
	}
}

// eventsOf answers what a filter of every event answers, whether its own
// are a run at the end, handed back with no copy, or are spread among
// another session's and the events before its start.
func TestEventsOfAnswersWhatAFilterAnswers(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	ev := func(id, session string, at int) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, Agent: "hub", Session: session, TS: t0.Add(time.Duration(at) * time.Minute)}
	}
	filter := func(a Agent, events []spec.SpoolEvent) []spec.SpoolEvent {
		var out []spec.SpoolEvent
		for _, e := range events {
			if e.Agent == a.Name && (a.Session == "" || e.Session == "" || e.Session == a.Session) &&
				(a.Session != "" || a.Started.IsZero() || !e.TS.Before(a.Started)) {
				out = append(out, e)
			}
		}
		return out
	}
	for name, c := range map[string]struct {
		a      Agent
		events []spec.SpoolEvent
		run    bool
	}{
		"its session's at the end":    {Agent{Name: "hub", Session: "s2"}, []spec.SpoolEvent{ev("1", "s1", 1), ev("2", "s1", 2), ev("3", "s2", 3), ev("4", "", 4)}, true},
		"a session-less event before": {Agent{Name: "hub", Session: "s2"}, []spec.SpoolEvent{ev("1", "", 1), ev("2", "s1", 2), ev("3", "s2", 3)}, false},
		"since its start, no session": {Agent{Name: "hub", Started: t0.Add(2 * time.Minute)}, []spec.SpoolEvent{ev("1", "s1", 1), ev("2", "s1", 2), ev("3", "s2", 3)}, true},
		"another agent's at the end":  {Agent{Name: "hub", Session: "s1"}, []spec.SpoolEvent{ev("1", "s1", 1), {ID: "2", Agent: "lead", TS: t0}}, false},
		"none its own":                {Agent{Name: "hub", Session: "s9"}, []spec.SpoolEvent{ev("1", "s1", 1)}, true},
		"every one its own":           {Agent{Name: "hub"}, []spec.SpoolEvent{ev("1", "s1", 1), ev("2", "s2", 2)}, true},
	} {
		got := eventsOf(c.a, c.events)
		if want := filter(c.a, c.events); !reflect.DeepEqual(idsOfSlice(got), idsOfSlice(want)) {
			t.Errorf("%s: %v, want %v", name, idsOfSlice(got), idsOfSlice(want))
		}
		shared := len(got) > 0 && &got[0] == &c.events[len(c.events)-len(got)]
		if c.run && len(got) > 0 && (!shared || cap(got) != len(got)) {
			t.Errorf("%s: its own run is a copy, or takes an append", name)
		}
	}
}

func idsOfSlice(events []spec.SpoolEvent) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.ID)
	}
	return out
}
