package cmd

import "strings"

// agentRun is what an agent's start passes the runtime that status says:
// its context limit, model and effort, the roster's with every level
// applied.
type agentRun struct {
	ContextLimit int    `json:"contextLimit,omitempty"`
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
}

// columns is the rest of an agent's line after its context, each led by
// ", ": its model and effort, its account, and the limit that holds it
// queued. "" when none is known.
func (a AgentStatus) columns() string {
	var out []string
	for _, c := range [][2]string{{"model", a.Model}, {"effort", a.Effort}, {"account", a.Account}, {"held by", a.holding()}, {"cpu", a.cpuWords()}} {
		if c[1] != "" {
			out = append(out, ", "+c[0]+" "+c[1])
		}
	}
	return strings.Join(out, "")
}

// holding is the limit that holds a queued agent, from its why, which
// only a queued agent's leads with "queued" (observe.QueuedWhy): a
// guard's reason, or an account's limit until it resets. "" otherwise.
func (a AgentStatus) holding() string {
	if until, ok := strings.CutPrefix(a.Why, "queued until "); ok {
		return "the account's limit until " + until
	}
	reason, _ := strings.CutPrefix(a.Why, "queued: ")
	if reason == a.Why {
		return ""
	}
	return reason
}
