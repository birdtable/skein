package cmd

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/view/read"
)

func paint(s string) string {
	switch contract.State(s) {
	case contract.Working, contract.Idle, contract.Starting:
		return con.Good(s)
	case contract.WaitingOnYou, contract.Queued, contract.Held, contract.StandingDown, contract.Unknown:
		return con.Attn(s)
	case contract.StoppedUnexpectedly:
		return con.Bad(s)
	default:
		return con.Note(s)
	}
}

func printAgent(prefix string, a AgentStatus) {
	line := con.Column(prefix+a.Name, 22) + con.Column(a.Role, 14) + con.Column(paint(a.State), 22) + con.Note(a.contextText()+a.columns())
	if a.Note != "" {
		line += con.Note(", " + a.Note)
	}
	if need := a.needText(); need != "" {
		line += "  " + con.Attn(need)
	}
	con.Log("%s", line)
	printUnder(prefix, a)
}

// printUnder is the lines under an agent's own: its config's change since its
// start, the calls refused it and why its state is what it is.
func printUnder(prefix string, a AgentStatus) {
	if c := a.Config; c != nil && c.Changed() {
		what := strings.Join(c.Fields(), ", ")
		if what == "" {
			what = "fields unread: " + c.Unread
		}
		con.Info("%s", con.Attn(strings.Repeat(" ", len(prefix))+"config changed since its start ("+shortHash(c.Started)+" → "+shortHash(c.Now)+"): "+what))
	}
	printEach(con.Note, strings.Repeat(" ", len(prefix)), a.details())
}

// contextText is a's context, none where status knows it runs nothing with
// the Engine down (settleEngineless).
func (a AgentStatus) contextText() string {
	if a.rests {
		return "no context"
	}
	return read.ContextText(a.Context, a.ContextLimit, a.ContextRise)
}
