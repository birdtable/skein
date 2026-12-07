package cmd

import (
	"github.com/birdtable/skein/internal/kernel/spec"
)

// conversation is whether agent's session has a transcript to resume, in
// any config home. A folder that cannot be found is unread.
func (fl *crew) conversation(agent, session string, also ...string) spec.Tri {
	return fl.conversationIn("", agent, session, also...)
}

// inHome says whether session's transcript is under the config home of a
// label, for the account rule: a label no home has is unread.
func (fl *crew) inHome(agent, session string) func(home string) spec.Tri {
	return func(label string) spec.Tri { return fl.conversationIn(label, agent, session) }
}

// sizeIn is the size of session's transcript for a move's plan line,
// read only when the rule asks; 0 where the runtime can't say.
func (fl *crew) sizeIn(label, session string) func() int64 {
	return func() int64 {
		if s, ok := fl.deps(nil).Runtime.(spec.Sizer); ok {
			n, _ := s.TranscriptSize(label, session)
			return n
		}
		return 0
	}
}

// conversationIn is conversation looked for in the home of label only, or in
// every home where label is "".
func (fl *crew) conversationIn(label, agent, session string, also ...string) spec.Tri {
	dir := ""
	if ag, ok := fl.Roster.Agent(agent); ok {
		if d, err := fl.Roster.AgentDir(fl.Dirs, ag); err == nil {
			dir = d
		}
	}
	return spec.Wired.Runtime("").Homes.ConversationIn(fl.Homes, label, dir, session, also...)
}
