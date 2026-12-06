// Package roster is what the roster says about its agents, as values the
// caller read from the files: it reads nothing itself.
package roster

// Sideways is the project's own reading of reports_to: a message
// goes up a reporting line, down it, to a sibling under one lead, or
// outside all three. The guard that collects sideways messages and
// the message rules ask this one definition.

// A Line is how a message's receiver stands to its sender.
type Line int

// The lines. Unknown is a sender or receiver the roster does not hold, or a
// reporting line that loops: never read as outside.
const (
	Unknown Line = iota
	Up
	Down
	Sibling
	Outside
)

func (l Line) String() string {
	return [...]string{"unknown", "up", "down", "sibling", "outside"}[l]
}

// A Roster is each agent's lead, by name, "" for one who reports to nobody.
type Roster struct {
	leads map[string]string
}

// New is the roster whose agents report to leads: agent to its reports_to.
func New(leads map[string]string) Roster {
	r := Roster{leads: make(map[string]string, len(leads))}
	for a, l := range leads {
		r.leads[a] = l
	}
	return r
}

// Sideways is how to stands to from: Up when to is from's lead or a lead
// above it, Down when from is to's, Sibling when both report to one lead,
// and Outside otherwise, two agents who report to nobody among them.
func (r Roster) Sideways(from, to string) Line {
	_, fok := r.leads[from]
	_, tok := r.leads[to]
	if !fok || !tok || from == to {
		return Unknown
	}
	above, ok := r.above(from)
	if !ok {
		return Unknown
	}
	if above[to] {
		return Up
	}
	below, ok := r.above(to)
	if !ok {
		return Unknown
	}
	if below[from] {
		return Down
	}
	if l := r.leads[from]; l != "" && l == r.leads[to] {
		return Sibling
	}
	return Outside
}

// above are the leads over a, up to the one who reports to nobody; false
// when the line loops.
func (r Roster) above(a string) (map[string]bool, bool) {
	out := map[string]bool{}
	for l := r.leads[a]; l != ""; l = r.leads[l] {
		if out[l] || l == a {
			return nil, false
		}
		out[l] = true
	}
	return out, true
}
