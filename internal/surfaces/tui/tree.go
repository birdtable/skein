package tui

// The Agents screen: one fleet's agents as a tree by who leads whom, each with
// its state and the one fact that matters for it. A tree too long for the
// terminal folds teams into one counted row each.

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A branch is one agent's row of the tree: the lines drawn before its name,
// how deep it is, everyone below it, and whether they are folded into its row.
type branch struct {
	Member
	lines  string
	depth  int
	under  []Member
	folded bool
}

// treeView is what a person did on the Agents screen: the agent selected, ""
// for none yet, and each team they folded (true) or opened (false).
type treeView struct {
	sel   string
	folds map[string]bool
}

// tree is r's agents, each lead before its team, without those below a lead
// folds holds true for. An agent whose lead is not in r is at the top, and so
// is the first of any that lead one another in a ring: none is left out.
func (r Roster) tree(folds map[string]bool) []branch {
	known, team, seen := map[string]bool{}, map[string][]Member{}, map[string]bool{}
	for _, a := range r.Members {
		known[a.Name] = true
		team[a.Lead] = append(team[a.Lead], a)
	}
	var out []branch
	var add func(a Member, before, joint, below string, depth int, show bool) []Member
	add = func(a Member, before, joint, below string, depth int, show bool) []Member {
		seen[a.Name] = true
		at := len(out)
		if show {
			out = append(out, branch{Member: a, lines: before + joint, depth: depth, folded: folds[a.Name]})
		}
		next := slices.DeleteFunc(slices.Clone(team[a.Name]), func(b Member) bool { return seen[b.Name] })
		var under []Member
		for i, b := range next {
			j, l := "├─ ", "│  "
			if i == len(next)-1 {
				j, l = "└─ ", "   "
			}
			under = append(append(under, b), add(b, before+below, j, l, depth+1, show && !folds[a.Name])...)
		}
		if show {
			out[at].under = under
			out[at].folded = out[at].folded && len(under) > 0
		}
		return under
	}
	for _, a := range r.Members {
		if a.Lead == "" || !known[a.Lead] {
			add(a, "", "", "", 0, true)
		}
	}
	for _, a := range r.Members {
		if !seen[a.Name] {
			add(a, "", "", "", 0, true)
		}
	}
	return out
}

// branches is the tree of the fleet on show in n lines: what a person folded
// or opened stays so, and past n lines it folds one team more at a time, the
// deepest and last first, and one with an agent down or needing you after the
// others. The top's own teams stay open, and so does every lead above a team a
// person opened, which folding it would hide.
func (m *Model) branches(n int) []branch {
	folds := map[string]bool{}
	maps.Copy(folds, m.agents.folds)
	needs, keep := m.needing(), m.above()
	for {
		tree := m.roster.tree(folds)
		if len(tree) <= n {
			return tree
		}
		at := m.foldNext(tree, needs, keep)
		if at < 0 {
			return tree
		}
		folds[tree[at].Name] = true
	}
}

// above is every lead above a team a person opened.
func (m *Model) above() map[string]bool {
	lead, out := m.leads(), map[string]bool{}
	for name, shut := range m.agents.folds {
		for up := lead[name]; !shut && up != "" && !out[up]; up = lead[up] {
			out[up] = true
		}
	}
	return out
}

// foldNext is the row of tree whose team is folded next for room, -1 for none:
// never one in keep, or one a person folded or opened.
func (m *Model) foldNext(tree []branch, needs map[string]*Need, keep map[string]bool) int {
	at, best := -1, 0
	for i, b := range tree {
		if _, said := m.agents.folds[b.Name]; said || keep[b.Name] || b.folded || b.depth == 0 || len(b.under) == 0 {
			continue
		}
		rank := b.depth
		if !slices.ContainsFunc(b.under, func(a Member) bool { return a.Status == StatusDown || needs[a.Name] != nil }) {
			rank += len(tree)
		}
		if rank >= best {
			at, best = i, rank
		}
	}
	return at
}

// needing is each agent of the fleet on show that needs a person, by name,
// with the oldest of its needs.
func (m *Model) needing() map[string]*Need {
	out := map[string]*Need{}
	for _, n := range m.world.needsOf(m.fleet) {
		if n.Agent != "" && out[n.Agent] == nil {
			out[n.Agent] = &n
		}
	}
	return out
}

// treeLines is how many lines the tree has.
func (m *Model) treeLines() int { return max(m.height-frameRows, 1) }

// leads is each agent of the roster on show with its lead.
func (m *Model) leads() map[string]string {
	out := map[string]string{}
	for _, a := range m.roster.Members {
		out[a.Name] = a.Lead
	}
	return out
}

// treeAt is the row of tree selected: the agent chosen, or the lead it is
// folded under; before a choice, the agent that has needed you longest, else
// the first. It is -1 for an empty tree.
func (m *Model) treeAt(tree []branch) int {
	lead, name := m.leads(), m.agents.sel
	for _, n := range m.world.needsOf(m.fleet) {
		if _, ok := lead[n.Agent]; ok && name == "" { // a need may name no agent of the roster
			name = n.Agent
		}
	}
	for range lead { // as many steps up as there are agents, so a ring ends
		if at := slices.IndexFunc(tree, func(b branch) bool { return b.Name == name }); at >= 0 {
			return at
		}
		name = lead[name]
	}
	return min(len(tree), 1) - 1
}

// onAgent is the tree's selected row, false on another screen or with none.
func (m *Model) onAgent() (branch, bool) {
	if m.screen != ScreenAgents || !m.roster.Read {
		return branch{}, false
	}
	tree := m.branches(m.treeLines())
	at := m.treeAt(tree)
	if at < 0 {
		return branch{}, false
	}
	return tree[at], true
}

// openAgents is the Agents screen on fleet, reading its agents.
func (m *Model) openAgents(fleet string) tea.Cmd {
	m.leave(fleet) // its overview named its warnings
	m.screen, m.fleet, m.agents = ScreenAgents, fleet, treeView{folds: map[string]bool{}}
	m.roster = Roster{Fleet: fleet}
	return m.readRoster()
}

// moveAgent moves the tree's selection one row.
func (m *Model) moveAgent(a keys.Action) {
	tree := m.branches(m.treeLines())
	if len(tree) > 0 {
		m.agents.sel = tree[keys.Selection{Row: m.treeAt(tree)}.Move(a, len(tree), 1).Row].Name
	}
}

// foldTeam is ← and → on the tree: → shows the selected agent's team, and ←
// folds it, or goes to the agent's lead where it has none to fold.
func (m *Model) foldTeam(shut bool) {
	b, ok := m.onAgent()
	switch {
	case !ok:
	case len(b.under) > 0 && b.folded != shut:
		m.agents.sel, m.agents.folds[b.Name] = b.Name, shut
	case shut && b.depth > 0:
		m.agents.sel = b.Lead
	}
}

// startsAgent is whether ↵ on the tree goes on to the selected agent's start:
// one that runs has none.
func (m *Model) startsAgent() bool {
	b, ok := m.onAgent()
	return ok && b.Status != StatusRunning
}

// opensAgent is whether ↵ on the tree opens the selected agent's screen: one
// that runs, where the app can read it.
func (m *Model) opensAgent() bool {
	b, ok := m.onAgent()
	return ok && b.Status == StatusRunning && m.agentSrc != nil
}

// openFromTree is ↵ on the tree: the agent's screen where it runs, else its
// start.
func (m *Model) openFromTree() tea.Cmd {
	if !m.opensAgent() {
		return m.startFromTree()
	}
	b, _ := m.onAgent()
	m.agents.sel = b.Name
	return m.openAgent(b.Name)
}

// startFromTree is the Start screen on the tree's selected agent, which esc
// leaves for the tree.
func (m *Model) startFromTree() tea.Cmd {
	b, ok := m.onAgent()
	if !ok || b.Status == StatusRunning {
		return nil
	}
	m.agents.sel = b.Name
	m.opened = &Hit{Fleet: m.fleet, Agent: b.Name} // its overview names it, where it runs by then
	cmd := m.startOn(m.fleet)
	m.pickNext, m.startOpenedFrom = b.Name, ScreenAgents
	return cmd
}

// fact is b's state in a person's four words, or unread, and the one fact that
// matters for it: what it needs of you, what it waits for, when it last did
// something, or what starts it; a folded team is counted between them.
func (m *Model) fact(b branch, needs map[string]*Need) string {
	word, says, need := wordUnread, "", needs[b.Name]
	switch b.Status {
	case StatusRunning:
		word = wordRunning
	case StatusDown:
		word = wordDown
		if b.Last != nil && !m.world.At.IsZero() {
			if says = "last active " + age(m.world.At.Sub(*b.Last)); m.world.At.Sub(*b.Last) >= time.Minute {
				says += " ago"
			}
		}
	case StatusQueued:
		word = wordQueued
		if slices.ContainsFunc(m.roster.Members, func(a Member) bool { return a.Name == b.Lead && a.Status != StatusRunning }) {
			says = "waits for " + b.Lead
		}
	case StatusHeld:
		word, says = wordOff, "you stopped it"
	case StatusOff:
		word = wordOff
		if b.OnDemand {
			says = "a note wakes it"
		}
	case StatusUnread:
	}
	if need != nil {
		says = "needs you: " + need.Reason
		if w := m.world.waited(*need); w != "" {
			says = "needs you, " + w + ": " + need.Reason
		}
	}
	if b.folded { // before the reason, the one part a narrow row may cut
		word += " · " + strconv.Itoa(len(b.under)) + " in its team" + counted(b.under, needs)
	}
	if says != "" {
		word += " · " + says
	}
	return word
}

// counted is how many of as need you, in brackets since they are counted again
// by where they stand, what a person must look at first, each left out at
// zero: " (1 needs you): 1 down, 2 running, 3 off".
func counted(as []Member, needs map[string]*Need) string {
	n, needing := map[Status]int{}, 0
	for _, a := range as {
		s := a.Status
		if s == StatusHeld {
			s = StatusOff
		}
		n[s]++
		if needs[a.Name] != nil {
			needing++
		}
	}
	need, parts := "", []string(nil)
	switch {
	case needing == 1:
		need = " (1 needs you)"
	case needing > 1:
		need = " (" + strconv.Itoa(needing) + " need you)"
	}
	for _, c := range []struct {
		s    Status
		word string
	}{{StatusDown, wordDown}, {StatusUnread, wordUnread}, {StatusRunning, wordRunning}, {StatusQueued, wordQueued}, {StatusOff, wordOff}} {
		if n[c.s] > 0 {
			parts = append(parts, strconv.Itoa(n[c.s])+" "+c.word)
		}
	}
	return need + ": " + strings.Join(parts, ", ")
}

// treeEdge is the Agents screen's words on the panel's top edge.
func (m *Model) treeEdge(f Fleet) string {
	switch r := m.roster; {
	case !r.Read && r.Why != "":
		return wordUnread
	case !r.Read:
		return wordReading
	}
	return m.world.edge(f)
}

// treeRows is the Agents screen: a row an agent, a folded team counted on its
// lead's row, and, where the tree is still too long, what is above and below
// counted: never cut silently.
func (m *Model) treeRows() []widgets.PanelRow {
	r := m.roster
	switch {
	case !r.Read && r.Why != "":
		return m.wrap("Couldn't read "+m.fleet+"'s agents: "+r.Why, false)
	case !r.Read:
		return []widgets.PanelRow{{Text: wordReading, Dim: true}}
	case len(r.Members) == 0:
		return []widgets.PanelRow{{Text: "It has no agents yet.", Dim: true}}
	}
	n := m.treeLines()
	tree, needs := m.branches(n), m.needing()
	at, width := m.treeAt(tree), 0
	for _, b := range tree {
		width = max(width, ansi.StringWidth(b.lines+b.Name))
	}
	rows := make([]widgets.PanelRow, len(tree))
	for i, b := range tree {
		text := padTo(b.lines+b.Name, width) + "   " + m.fact(b, needs)
		rows[i] = widgets.PanelRow{Text: text, Sel: i == at}
	}
	if len(rows) <= n || n < 3 {
		return window(rows, n)
	}
	from := min(max(at-n+2, 0), len(rows)-n)
	out := slices.Clone(rows[from : from+n])
	if from > 0 {
		out[0] = widgets.PanelRow{Text: "↑ " + strconv.Itoa(from+1) + " more", Dim: true}
	}
	if left := len(rows) - from - n; left > 0 {
		out[n-1] = widgets.PanelRow{Text: "↓ " + strconv.Itoa(left+1) + " more", Dim: true}
	}
	return out
}

// treeKeys is the Agents screen's own keys.
func (m *Model) treeKeys() []widgets.Key {
	out := []widgets.Key{{Cap: capEsc, Words: wordBack}, {Cap: "↑↓", Words: wordMove, Least: true}}
	if b, ok := m.onAgent(); ok && len(b.under) > 0 {
		if b.folded {
			out = append(out, widgets.Key{Cap: "→", Words: "show its team"})
		} else {
			out = append(out, widgets.Key{Cap: "←", Words: "fold its team"})
		}
	}
	if m.startsAgent() {
		out = append(out, widgets.Key{Cap: "↵", Words: "start …"})
	} else if m.opensAgent() {
		out = append(out, widgets.Key{Cap: "↵", Words: wordOpen})
	}
	return out
}

// treeScopes is the keys the Agents screen takes.
func (m *Model) treeScopes() []keys.Scope {
	out := []keys.Scope{keys.Tree, keys.Rows, keys.Finds, keys.All}
	if m.startsAgent() || m.opensAgent() {
		out = append(out, keys.Move)
	}
	return out
}
