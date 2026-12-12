package cmd

import (
	"strconv"
	"strings"
	"time"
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

// cpuWords is the CPU time an agent's processes used over the last 12 hours
// and how much of it ran outside a skein job, "" where none was read.
func (a AgentStatus) cpuWords() string {
	if a.CPU == nil {
		return ""
	}
	w := durationWords(time.Duration(a.CPU.Seconds * float64(time.Second)))
	if a.CPU.Outside > 0 {
		w += ", " + durationWords(time.Duration(a.CPU.Outside*float64(time.Second))) + " outside a job"
	}
	return w + " in " + strconv.Itoa(int(a.CPU.Window.Hours())) + "h"
}

// durationWords is d to the second below an hour and to the minute above.
func durationWords(d time.Duration) string {
	if d >= time.Hour {
		return d.Truncate(time.Minute).String()
	}
	return d.Truncate(time.Second).String()
}
