package cmd

import "strconv"

// details are the lines under an agent's row: the deny rules that refused
// it today, and why its state is unknown (#3590).
func (a AgentStatus) details() []string {
	var out []string
	for _, d := range a.Denied {
		out = append(out, "refused today by "+d.Rule+": "+strconv.Itoa(d.Count))
	}
	if a.Why != "" && a.holding() == "" { // a queued agent's is on its line
		out = append(out, a.Why)
	}
	return out
}
