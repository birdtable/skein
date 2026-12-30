package watch

import (
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Check is a one-shot a session set for itself with CronCreate. It lives
// in that session alone, so a seat closed over its time never gets it.
type Check struct {
	ID, Session, Prompt string
	Set, At             time.Time
}

// Checks is the one-shots mine's events set and did not drop, oldest first.
func Checks(mine []spec.SpoolEvent) []Check {
	var out []Check
	for _, e := range mine {
		if id, ok := e.Data[spec.KeyCheckDropped].(string); ok {
			out = slices.DeleteFunc(out, func(c Check) bool { return c.ID == id })
		}
		id, ok := e.Data[spec.KeyCheck].(string)
		if !ok {
			continue
		}
		s, _ := e.Data[spec.KeyCheckAt].(string) //nolint:errcheck // no time: no check
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			continue
		}
		prompt, _ := e.Data[spec.KeyCheckPrompt].(string) //nolint:errcheck // an empty prompt is still a wake
		out = append(out, Check{ID: id, Session: e.Session, Prompt: prompt, Set: e.TS, At: at})
	}
	return out
}

// Missed is whether c's session was not running at c's time: it ended and
// had not come back, another session had taken its seat, or the seat was
// paused. It is judged at that time, however late it is asked. mine is the
// agent's events and paused when a park closed it, for a session whose end
// no hook told.
func (c Check) Missed(mine []spec.SpoolEvent, paused []time.Time) bool {
	type turn struct {
		at   time.Time
		runs bool
	}
	var turns []turn
	for _, e := range mine {
		switch {
		case e.Kind == spec.SpoolSessionStart:
			turns = append(turns, turn{e.TS, e.Session == c.Session})
		case e.Kind == spec.SpoolSessionEnd && e.Session == c.Session:
			turns = append(turns, turn{e.TS, false})
		}
	}
	for _, at := range paused {
		turns = append(turns, turn{at, false})
	}
	slices.SortStableFunc(turns, func(a, b turn) int { return a.at.Compare(b.at) })
	runs := true
	for _, t := range turns {
		if t.at.After(c.Set) && !t.at.After(c.At) {
			runs = t.runs
		}
	}
	return !runs
}
