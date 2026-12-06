// Package cause is attribution's rule for whose a step's cost is (12.1
// principle 8): the agent's work, the engine's, or a team hook's. It does no
// I/O: the feeders hand it what a step says and record what it decides.
package cause

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

// Of is the cause of s. A team hook's output is the team's, what skein put
// into the step is the engine's under its ref, and the rest is the agent's
// work. An origin the runtime names that skein does not know is work marked
// unread, and so is an engine ref outside the list: the engine is
// charged only for what it is known to have written.
func Of(s contract.Step) contract.Cause {
	switch {
	case s.TeamHook != "":
		return contract.Cause{Kind: contract.KindTeam, Ref: contract.RefHook + s.TeamHook}
	case s.Engine != "" && engineRef(s.Engine):
		return contract.Cause{Kind: contract.KindEngine, Ref: s.Engine}
	case s.Engine != "":
		return contract.Cause{Kind: contract.KindWork, Unread: true}
	}
	switch s.Origin {
	case contract.OriginHuman, contract.OriginPeer, contract.OriginScheduled, contract.OriginSystem:
		return contract.Cause{Kind: contract.KindWork}
	}
	return contract.Cause{Kind: contract.KindWork, Unread: true}
}

// engineRef is whether ref is one of the engine's: a word of the
// list, or a hook's or a command's ref with its name.
func engineRef(ref string) bool {
	switch ref {
	case contract.RefBrief, contract.RefRefusal, contract.RefNote, contract.RefMessage, contract.RefWake:
		return true
	}
	for _, p := range []string{contract.RefHook, contract.RefCLI} {
		if name, ok := strings.CutPrefix(ref, p); ok && name != "" {
			return true
		}
	}
	return false
}
