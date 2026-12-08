package cmd

import (
	"strconv"
	"strings"
)

// details are the lines under an agent's row: the deny rules that refused
// it today, and why its state is unknown (#3590) or what holds it queued.
func (a AgentStatus) details() []string {
	var out []string
	for _, d := range a.Denied {
		out = append(out, "refused today by "+d.Rule+": "+strconv.Itoa(d.Count))
	}
	if a.Why != "" {
		out = append(out, capWords(a.Why))
	}
	return out
}

// capWords names the cap a queued agent's why speaks of: the guard's "cap"
// is skein.toml's, which a team's share is of too, so a person reads it
// apart from the machine cap. JSON and the view keep the guard's words.
func capWords(why string) string {
	why = strings.Replace(why, "queued: cap ", "queued: skein.toml's cap ", 1)
	return strings.Replace(why, " of cap ", " of skein.toml's cap ", 1)
}
