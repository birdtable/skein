package ledger

import (
	"fmt"
	"strings"
	"time"
)

// What a with-you line holds, as its reason begins.
const (
	WithYouPark = "refused park"
	WithYouStop = "refused stop"
	HeldNote    = "held note"
	Released    = "released note"
	// ReachedNote is a message that reached an agent during a focus
	// without being held: sent where no skein hook runs.
	ReachedNote = "unheld message"
)

// WithYouLine is the line for a park, stop or note held while the operator
// has focused on agent: what was held, who asked, and until when.
func WithYouLine(at time.Time, project, agent, what, why, by string) Line {
	return Line{At: at, Project: project, Agent: agent, Action: WithYou, By: by, Reason: what + ": " + why}
}

// ReleasedLine is the line for a held note delivered once the focus ended,
// with the minutes it waited.
func ReleasedLine(at time.Time, project, agent, id string, held time.Duration) Line {
	m := int(held.Round(time.Minute) / time.Minute)
	return Line{At: at, Project: project, Agent: agent, Action: WithYou, Minutes: m,
		Reason: fmt.Sprintf("%s %s: delivered after %d min held while the operator was focused on the agent", Released, id, m)}
}

// A WithYouCount is what a focus held for one agent, so it can be tuned
// from data.
type WithYouCount struct {
	Parks, Stops, Notes, Minutes int
	// Unheld is the messages that reached it during a focus with no hook
	// to hold them.
	Unheld int
}

// WithYouCounts is the parks and stops refused, the notes held and the
// minutes they waited, per agent.
func WithYouCounts(lines []Line) map[string]WithYouCount {
	out := map[string]WithYouCount{}
	for _, l := range lines {
		if l.Action != WithYou {
			continue
		}
		c := out[l.Agent]
		switch {
		case strings.HasPrefix(l.Reason, WithYouPark):
			c.Parks++
		case strings.HasPrefix(l.Reason, WithYouStop):
			c.Stops++
		case strings.HasPrefix(l.Reason, HeldNote):
			c.Notes++
		case strings.HasPrefix(l.Reason, Released):
			c.Minutes += l.Minutes
		case strings.HasPrefix(l.Reason, ReachedNote):
			c.Unheld++
		}
		out[l.Agent] = c
	}
	return out
}
