package observe

import (
	"cmp"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Denial is how many calls one deny rule refused an agent today.
type Denial struct {
	Rule  string `json:"rule"`
	Count int    `json:"count"`
}

// MarkDenied sets each agent's refusals by deny rule since the day began,
// in UTC as the spool's days run, from the guard's own events (#3590). at
// names an agent and where its count goes. with, where it is not nil, adds
// the events only the Engine's rows hold; why it could not is the caller's
// to say. A spool that can't be read marks
// nothing: no count is shown, never a 0.
func MarkDenied[A any](d paths.Dirs, project string, now time.Time, agents []A, with func(from, to time.Time, lines []spec.SpoolEvent) []spec.SpoolEvent, at func(*A) (string, *[]Denial)) {
	from := now.UTC().Truncate(24 * time.Hour)
	ev, err := spool.Between(d, project, from, now)
	if err != nil {
		return
	}
	if with != nil {
		ev.Events = with(from, now, ev.Events)
	}
	for i := range agents {
		name, out := at(&agents[i])
		*out = denials(ev.Of(name))
	}
}

// denials counts the refusals of events that name their rule, by rule.
func denials(events []spec.SpoolEvent) []Denial {
	n := map[string]int{}
	for _, e := range events {
		if e.Kind == spool.GuardDecision && e.Str("rule") != "" {
			n[e.Str("rule")]++
		}
	}
	var out []Denial
	for rule, count := range n {
		out = append(out, Denial{Rule: rule, Count: count})
	}
	slices.SortFunc(out, func(a, b Denial) int { return cmp.Compare(a.Rule, b.Rule) })
	return out
}
