package cmd

// What the status of a fleet at rest says beside its one line: that the reading
// it is from is old, and the notes that wait for its agents, which have no row
// there to say them.

import (
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A restNote is a note that waits, and who for.
type restNote struct{ agent, note string }

// restNamed is how many agents that say the same are named before they are
// counted: an inbox that can't be read is one line, not one an agent.
const restNamed = 3

// restNotes is each note that waits for one of agents, in their order.
func restNotes(agents []AgentStatus) []restNote {
	by, order := map[string][]string{}, []string{}
	for _, a := range agents {
		for _, note := range lifecycle.HeldIn(a.Note) {
			if by[note] == nil {
				order = append(order, note)
			}
			by[note] = append(by[note], a.Name)
		}
	}
	var out []restNote
	for _, note := range order {
		who := by[note]
		if len(who) > restNamed {
			who = []string{plural(len(who), "agent", "agents")}
		}
		for _, agent := range who {
			out = append(out, restNote{agent, note})
		}
	}
	return out
}

// oldReading is line, what status says first of the reading r is from, but none
// where that is a young one of the Engine's: a fleet at rest is one line.
func oldReading(r StatusReport, line []string) []string {
	if r.Reading != nil && fleetNow().Sub(r.Reading.At) <= spec.ReadingStaleAfter {
		return nil
	}
	return line
}

// printRestNotes prints the notes that wait for agents, a line each.
func printRestNotes(agents []AgentStatus) {
	notes, wide := restNotes(agents), 0
	for _, n := range notes {
		wide = max(wide, len(n.agent))
	}
	for i, n := range notes {
		if i == 0 {
			con.Log("")
		}
		con.Info("%s", con.Column(n.agent, wide+3)+con.Note(n.note))
	}
}

// restNotesOf is restNotes of fleet's agents as the app lists them, from the
// fleet's inbox read once.
func restNotesOf(d paths.Dirs, fleet string, agents []api.Agent, now time.Time) []string {
	defer inbox.ReadOnce(d, fleet)()
	var of []AgentStatus
	for _, a := range agents {
		if a.Kind == declaredKind {
			of = append(of, AgentStatus{Name: a.Name, Note: lifecycle.WithHeld("", lifecycle.HeldFor(d, fleet, a.Name, now))})
		}
	}
	var out []string
	for _, n := range restNotes(of) {
		out = append(out, n.agent+"   "+n.note)
	}
	return out
}
