package watch

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// eventsOf answers what a filter of every event answers, oldest first and
// newest first, whether its own are a run at the end or are spread among
// another session's and the events before its start, and copies no row.
func TestEventsOfAnswersWhatAFilterAnswers(t *testing.T) { //nolint:paralleltest // it counts allocations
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
		mine := eventsOf(c.a, c.events)
		if mine.run != c.run {
			t.Errorf("%s: read as a run %v, want %v", name, mine.run, c.run)
		}
		var got, back []string
		for e := range mine.all() {
			got = append(got, e.ID)
		}
		for e := range mine.latest() {
			back = append(back, e.ID)
		}
		slices.Reverse(back)
		if want := idsOfSlice(filter(c.a, c.events)); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(back, want) {
			t.Errorf("%s: %v, and newest first %v; want %v", name, got, back, want)
		}
		if n := testing.AllocsPerRun(10, func() {
			for range eventsOf(c.a, c.events).all() {
			}
		}); n > 1 {
			t.Errorf("%s: a read of its own allocates %v times, want its one view at most", name, n)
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
