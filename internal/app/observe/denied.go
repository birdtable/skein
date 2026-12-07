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
// in UTC, from the guard's own events (#3590). at names an agent and where
// its count goes. The events are the wired event source's, skein-engine's
// rows. What it returns is why they could not be read, and then it marks
// nothing: no count is shown, never a 0.
func MarkDenied[A any](d paths.Dirs, project string, now time.Time, agents []A, at func(*A) (string, *[]Denial)) (unread []string) {
	from := now.UTC().Truncate(24 * time.Hour)
	ev, err := guardEvents(d, project, from, now)
	if err != nil {
		ev.Unread = []string{err.Error()}
	}
	if len(ev.Unread) > 0 {
		for _, why := range ev.Unread {
			unread = append(unread, "today's refusals: "+why)
		}
		return unread
	}
	for i := range agents {
		name, out := at(&agents[i])
		*out = denials(ev.Of(name))
	}
	return nil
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

// guardEvents is project's events from from to to, asked for the guard's
// decisions. No event source wired is an error.
func guardEvents(d paths.Dirs, project string, from, to time.Time) (spec.SpoolRead, error) {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return spec.SpoolRead{}, err
	}
	return spec.ReadKind(src, project, spool.GuardDecision, from, to)
}
