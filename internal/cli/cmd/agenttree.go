package cmd

// skein agent's tree: every agent under its lead, with its state and the one
// fact that matters for it. One team of it with --team, one line an agent with
// --plain, and a team folded into one counted row where the tree is taller
// than the terminal.

import (
	"bytes"
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// typedRows is the rows a terminal keeps for what the command does not print:
// the line that was typed and the prompt after it.
const typedRows = 2

// fact is what matters of a beside its state: what holds its start and what the
// runtime notes of it, else since when it is down, else its context where it
// needs nothing of a person, which needText says after it. A note that is that
// need, as a permission prompt is, is needText's alone.
func (a AgentStatus) fact() string {
	note := a.Note
	if note == a.Needs {
		note = ""
	}
	says := strings.Trim(a.holding()+", "+note, ", ") // the reason as it stands: the state beside it says queued
	if says == "" {
		says = a.downSince()
	}
	if says == "" && a.Needs == "" {
		says = a.contextText()
	}
	return says
}

// downSince is since when an agent that fell or ended is down, by
// skein-engine's row; "" for one that runs, or whose row does not say.
func (a AgentStatus) downSince() string {
	s := contract.State(a.State)
	if s != contract.StoppedUnexpectedly && s != contract.Exited || a.Engine == nil || a.Engine.State != spec.AgentStopped || a.Engine.Since.IsZero() {
		return ""
	}
	at, layout := a.Engine.Since.Local(), "15:04"
	if fleetNow().Sub(at) >= 24*time.Hour {
		layout = "2 Jan 15:04"
	}
	return "down since " + at.Format(layout)
}

// noTeam is why team is none of f's, "" where it is one.
func noTeam(f *formation.Formation, team string) string {
	if _, ok := f.Teams[team]; ok {
		return ""
	}
	why := f.Project + " has no team " + strconv.Quote(team)
	if near := nearest.Name(team, slices.Sorted(maps.Keys(f.Teams))); near != "" {
		return why + ". Did you mean " + near + "?"
	}
	return why + ": " + names.Tool + " " + names.Team + " lists them"
}

// printPlain prints r's agents in the tree's order, one a line and no drawing:
// the name, the kind, the lead, the state and what matters of it, a tab
// between each, led by the fleet's name where fleets is set, as the lines of
// several are printed. What was not read goes to stderr, so every line on stdout is an
// agent's, and the exit code is as the tree's.
func printPlain(r StatusReport, fleets bool) int {
	t := treeOf(r.Agents, nil)
	var walk func(parent string)
	walk = func(parent string) {
		for _, n := range t.under[parent] {
			a := n.agent
			row := []any{a.Name, a.Role, a.ReportsTo, a.State, a.plainFact()}
			if fleets {
				row = append([]any{r.Project}, row...)
			}
			con.Log(strings.Repeat("%s\t", len(row)-1)+"%s", row...)
			walk(n.key)
		}
	}
	for _, top := range t.tops {
		walk(top)
	}
	for _, u := range r.Unread {
		ui.Warn("not read: %s", u)
	}
	if r.NoList != "" {
		ui.Warn("%s", r.NoList)
		return ending.Code(ending.Failed)
	}
	return 0
}

// plainFact is a's fact on one line, with why its state is what it is, which
// the tree says under its row, and what it needs of a person.
func (a AgentStatus) plainFact() string {
	says := []string{a.fact(), "", a.needText()}
	if a.holding() == "" {
		says[1] = a.Why
	}
	line := strings.Join(slices.DeleteFunc(says, func(s string) bool { return s == "" }), "; ")
	return strings.Join(strings.Fields(line), " ") // an error read holds what breaks a line or its cells
}

// A treeNode is one row of the tree: an agent, or a team folded into one.
type treeNode struct {
	key   string
	agent AgentStatus
	team  string // the folded team, "" for an agent
	of    []AgentStatus
}

// A tree is the rows by what they stand under, and the tops: who the agents
// answer to that are no rows of it, the operator, or a team's lead's own lead.
type tree struct {
	tops  []string
	under map[string][]treeNode
}

// teamKey is a folded team's key, which no agent's name is: a name has no space.
func teamKey(team string) string { return "team " + team }

// treeOf is agents as a tree, each team in folded as one row in the place of
// its first agent, with whoever answers to one of its agents under it.
func treeOf(agents []AgentStatus, folded []string) tree {
	kids, known := map[string][]AgentStatus{}, map[string]AgentStatus{}
	for _, a := range agents {
		kids[a.ReportsTo] = append(kids[a.ReportsTo], a)
		known[a.Name] = a
	}
	in := func(a AgentStatus) bool { return a.Team != "" && slices.Contains(folded, a.Team) }
	t := tree{under: map[string][]treeNode{}}
	rows := map[string]*[]AgentStatus{}
	var place func(lead, row string)
	place = func(lead, row string) {
		for _, a := range kids[lead] {
			if !in(a) {
				t.under[row] = append(t.under[row], treeNode{key: a.Name, agent: a})
				place(a.Name, a.Name)
				continue
			}
			key := teamKey(a.Team)
			if rows[key] == nil {
				rows[key] = &[]AgentStatus{}
				t.under[row] = append(t.under[row], treeNode{key: key, team: a.Team})
			}
			*rows[key] = append(*rows[key], a)
			place(a.Name, key)
		}
	}
	for _, a := range agents {
		if _, ok := known[a.ReportsTo]; !ok && !slices.Contains(t.tops, a.ReportsTo) {
			t.tops = append(t.tops, a.ReportsTo)
			place(a.ReportsTo, a.ReportsTo)
		}
	}
	for _, nodes := range t.under {
		for i := range nodes {
			if of := rows[nodes[i].key]; of != nil {
				nodes[i].of = *of
			}
		}
	}
	return t
}

// print draws t from each top down.
func (t tree) print() {
	var walk func(parent, indent string)
	walk = func(parent, indent string) {
		for i, n := range t.under[parent] {
			branch, next := "|- ", "|  "
			if i == len(t.under[parent])-1 {
				branch, next = "`- ", "   "
			}
			if n.team != "" {
				printFolded(indent+branch, n)
			} else {
				printLeaf(indent+branch, n.agent)
			}
			walk(n.key, indent+next)
		}
	}
	for _, top := range t.tops {
		con.Log("%s", top)
		walk(top, "")
	}
}

// printedRows is how many rows of the terminal what say prints takes, of which it
// prints none.
func printedRows(say func()) int {
	var said bytes.Buffer
	con.Capture(&said, say)
	return bytes.Count(said.Bytes(), []byte("\n"))
}

// printTree draws r's agents under their leads, from the operator down. Where
// the terminal is too short for it and the beside rows the command prints
// above and below it, teams are folded one by one until it fits: those nobody
// is needed in first, the largest first.
func printTree(r StatusReport, beside int) {
	if len(r.Agents) == 0 {
		con.Log("%s", formation.Operator)
		return
	}
	t := treeOf(r.Agents, nil)
	if height := con.Terminal().Height; height > 0 {
		room := height - typedRows - beside
		var folded []string
		for _, team := range foldOrder(r.Agents) {
			if printedRows(t.print) <= room {
				break
			}
			folded = append(folded, team)
			t = treeOf(r.Agents, folded)
		}
	}
	t.print()
}

// foldOrder is the teams of agents that a row can stand for, more than one
// agent each, in the order they are folded.
func foldOrder(agents []AgentStatus) []string {
	size, needs := map[string]int{}, map[string]int{}
	for _, a := range agents {
		size[a.Team]++
		if a.Needs != "" {
			needs[a.Team]++
		}
	}
	var out []string
	for team, n := range size {
		if team != "" && n > 1 {
			out = append(out, team)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(min(needs[a], 1), min(needs[b], 1)), cmp.Compare(size[b], size[a]), cmp.Compare(a, b))
	})
	return out
}

// printFolded is a folded team's row: how many agents it has, how many of
// them in each state and needing a person, and the line that shows them.
func printFolded(prefix string, n treeNode) {
	count, states, needs := map[string]int{}, []string(nil), 0
	for _, a := range n.of {
		if count[a.State]++; count[a.State] == 1 {
			states = append(states, a.State)
		}
		if a.Needs != "" {
			needs++
		}
	}
	says := make([]string, 0, len(states))
	for _, s := range states {
		says = append(says, strconv.Itoa(count[s])+" "+paint(s))
	}
	line := con.Column(prefix+n.team, 22) + con.Column(plural(len(n.of), "agent", "agents"), 14) + strings.Join(says, ", ")
	if needs > 0 {
		line += "  " + con.Attn(plural(needs, "needs", "need")+" you")
	}
	con.Log("%s  %s", line, con.Note(names.Tool+" "+names.Agent+" --team "+n.team))
}

// printLeaf is an agent's row of the tree, its state and its fact, and the
// lines under it.
func printLeaf(prefix string, a AgentStatus) {
	line := con.Column(prefix+a.Name, 22) + con.Column(a.Role, 14) + con.Column(paint(a.State), 22)
	fact, need := a.fact(), a.needText()
	if fact != "" {
		line += con.Note(fact)
		if need != "" {
			line += "  "
		}
	}
	if need != "" {
		line += con.Attn(need)
	}
	con.Log("%s", line)
	printUnder(prefix, a)
}
