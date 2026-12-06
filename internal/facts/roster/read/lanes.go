package read

// [lanes] declares the pairs and groups of agents that may message each
// other across teams, besides the chain of a lead and its reports (#1903,
// G-522): `[lanes] review = ["builder-2", "reviewer"]`. Each lane names two
// or more of the roster's agents. Nothing sends by it.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// KeyLanes is the table that declares the lanes.
const KeyLanes = "lanes"

// A Lane is one [lanes] entry: its name, the agents it joins, and its line.
type Lane struct {
	Name   string
	Agents []string
	At     Source
}

// Lanes are a roster's lanes, by name.
type Lanes []Lane

// Joins is whether a lane holds both a and b, so they may message each
// other across teams.
func (ls Lanes) Joins(a, b string) bool {
	return a != b && slices.ContainsFunc(ls, func(l Lane) bool { return slices.Contains(l.Agents, a) && slices.Contains(l.Agents, b) })
}

// RosterLanes reads skein.toml's [lanes], shown as show: each lane a list
// of two or more of the roster's agents, from [agents] and [[agent]]
// alike. A lane that names an agent the roster lacks is refused whole, a
// finding at its line that names the nearest agent, so no unknown name
// opens a lane; so is a lane that is no list of names, names one twice,
// or joins fewer than two. A [lanes] that is no table is a finding, and
// the roster has no lanes.
func RosterLanes(show string, src []byte) (Lanes, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	v, ok := m[KeyLanes]
	if !ok {
		return nil, nil, nil
	}
	lines := keyLines(src)
	table, ok := v.(map[string]any)
	if !ok {
		return nil, []Finding{{At: Source{Level: Project, File: show, Line: lineOf(lines, KeyLanes)}, Key: KeyLanes,
			Text: `lanes: a table of lanes, each a list of agents, such as [lanes] review = ["builder-2", "reviewer"]`}}, nil
	}
	var agents []string
	for _, a := range rosterAgents(m) {
		agents = append(agents, a.name)
	}
	names := make([]string, 0, len(table))
	for name := range table {
		names = append(names, name)
	}
	slices.Sort(names)
	var out Lanes
	var finds []Finding
	for _, name := range names {
		at := Source{Level: Project, File: show, Line: lineOf(lines, KeyLanes+"."+name)}
		members, why := laneMembers(table[name], agents)
		if why != "" {
			finds = append(finds, Finding{At: at, Key: KeyLanes, Text: fmt.Sprintf("lanes.%s: %s", name, why)})
			continue
		}
		out = append(out, Lane{Name: name, Agents: members, At: at})
	}
	return out, finds, nil
}

// laneMembers is v as a lane's agents, each one of agents, or why it is
// not one.
func laneMembers(v any, agents []string) ([]string, string) {
	list, ok := v.([]any)
	if !ok {
		return nil, `a list of the agents it joins, such as ["builder-2", "reviewer"]`
	}
	var out []string
	for _, x := range list {
		n, ok := x.(string)
		if !ok || n == "" {
			return nil, "each agent is a name in quotes"
		}
		if !slices.Contains(agents, n) {
			why := fmt.Sprintf("%q is no agent on the roster", n)
			if near := nearest.Name(n, agents); near != "" {
				why += fmt.Sprintf("; did you mean %q?", near)
			}
			return nil, why
		}
		if slices.Contains(out, n) {
			return nil, fmt.Sprintf("%q is named twice", n)
		}
		out = append(out, n)
	}
	if len(out) < 2 {
		return nil, "a lane joins two agents or more, " + strings.Join(append([]string{"it names"}, quoteAll(out)...), " ")
	}
	return out, ""
}

// quoteAll is each of s in quotes, or "none" for no name.
func quoteAll(s []string) []string {
	if len(s) == 0 {
		return []string{"none"}
	}
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = fmt.Sprintf("%q", x)
	}
	return out
}
