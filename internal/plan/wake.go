package plan

import "slices"

// An Event is one thing that happened that a round runs for: What, a
// ledger line's action, a session event's kind or the name of a rule whose
// time came, to Agent, "" for the whole fleet's. Why is the round's why.
type Event struct{ Agent, What, Why string }

// A Wake is what a round runs for: the events that came by its start.
type Wake struct {
	// Why is the first event's.
	Why string
	// Agents are the agents the events happened to, each once, in the order
	// they came: the round reads and decides for them alone. None is the
	// whole fleet, as for the first round and the safety round.
	Agents []string
}

// WakeOf is first and rest as one wake: their agents, or the whole fleet
// where any of them is no one agent's.
func WakeOf(first Event, rest ...Event) Wake {
	w := Wake{Why: first.Why}
	for _, e := range append([]Event{first}, rest...) {
		if e.Agent == "" {
			return Wake{Why: first.Why}
		}
		if !slices.Contains(w.Agents, e.Agent) {
			w.Agents = append(w.Agents, e.Agent)
		}
	}
	return w
}

// Acts is whether a changes something of its agent: a start, a stand-down,
// a park or a relink, never a line that leaves the agent as it is.
func (a Action) Acts() bool {
	return a.Starts() || a.Do == Sleep || a.Do == Park || a.Do == Relink
}
