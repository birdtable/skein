package cmd

import (
	"strconv"
	"strings"
)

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
	for _, c := range [][2]string{{"model", a.Model}, {"effort", a.Effort}, {"account", a.Account}, {"held by", a.holding()}} {
		if c[1] != "" {
			out = append(out, ", "+c[0]+" "+c[1])
		}
	}
	if w := a.waiting(); w != "" {
		out = append(out, ", "+w)
	}
	return strings.Join(out, "")
}

// waiting is the notes in an agent's inbox not read yet, in words: none
// is "", and an inbox that could not be read says so.
func (a AgentStatus) waiting() string {
	switch {
	case a.WaitingUnread != "":
		return "inbox unread"
	case a.Waiting == 1:
		return "1 note waiting (not read yet)"
	case a.Waiting > 1:
		return strconv.Itoa(a.Waiting) + " notes waiting (not read yet)"
	}
	return ""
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
