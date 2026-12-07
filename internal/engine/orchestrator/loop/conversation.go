package loop

import (
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Conversation is whether agent's session has a transcript to resume, in
// any config home. A folder that cannot be found is unread.
func (fl *Crew) Conversation(agent, session string, also ...string) spec.Tri {
	return fl.ConversationIn("", agent, session, also...)
}

// InHome says whether session's transcript is under the config home of a
// label, for the account rule: a label no home has is unread.
func (fl *Crew) InHome(agent, session string) func(home string) spec.Tri {
	return func(label string) spec.Tri { return fl.ConversationIn(label, agent, session) }
}

// ConversationIn is Conversation looked for in the home of label only, or in
// every home where label is "".
func (fl *Crew) ConversationIn(label, agent, session string, also ...string) spec.Tri {
	dir := ""
	if ag, ok := fl.Roster.Agent(agent); ok {
		if d, err := fl.Roster.AgentDir(fl.Dirs, ag); err == nil {
			dir = d
		}
	}
	return spec.Wired.Runtime("").Homes.ConversationIn(fl.Homes, label, dir, session, also...)
}
