package cmd

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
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

// contextText is a's context as status says it: used, of its limit, and
// how fast it rises.
func (a AgentStatus) contextText() string {
	ctx := "context unread"
	if a.Context != nil {
		ctx = "context " + commas(*a.Context)
	}
	if a.ContextLimit > 0 {
		ctx += " of " + commas(a.ContextLimit)
	}
	return ctx + read.RiseText(a.ContextRise, a.Context, a.ContextLimit)
}

func printAgent(prefix string, a AgentStatus) {
	line := con.Column(prefix+a.Name, 22) + con.Column(a.Role, 14) + con.Column(paint(a.State), 22) + con.Note(a.contextText())
	if a.Note != "" {
		line += con.Note(", " + a.Note)
	}
	con.Log("%s", line)
	if c := a.Config; c != nil && c.Changed() {
		what := strings.Join(c.Fields(), ", ")
		if what == "" {
			what = "fields unread: " + c.Unread
		}
		con.Info("%s", con.Attn(strings.Repeat(" ", len(prefix))+"config changed since its start ("+shortHash(c.Started)+" → "+shortHash(c.Now)+"): "+what))
	}
	printEach(con.Note, strings.Repeat(" ", len(prefix)), a.details())
}

// printTree draws the formation from the operator down, through each lead to its agents.
func printTree(r StatusReport) {
	kids := map[string][]AgentStatus{}
	for _, a := range r.Agents {
		kids[a.ReportsTo] = append(kids[a.ReportsTo], a)
	}
	con.Log("%s", formation.Operator)
	var walk func(parent, indent string)
	walk = func(parent, indent string) {
		for i, a := range kids[parent] {
			branch, next := "|- ", "|  "
			if i == len(kids[parent])-1 {
				branch, next = "`- ", "   "
			}
			printAgent(indent+branch, a)
			walk(a.Name, indent+next)
		}
	}
	walk(formation.Operator, "")
}
