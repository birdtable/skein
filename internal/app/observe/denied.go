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
// names an agent and where its count goes. A spool that can't be read marks
// nothing: no count is shown, never a 0.
func MarkDenied[A any](d paths.Dirs, project string, now time.Time, agents []A, at func(*A) (string, *[]Denial)) {
	ev, err := spool.Between(d, project, now.UTC().Truncate(24*time.Hour), now)
	if err != nil {
		return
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
