package read

// woken_by names the agents that may wake an on-demand agent with a note
// (#160): an agent's own key, in the roster's [agents] line or [[agent]]
// block, or a kind's, for every agent of the kind. A person may always wake
// one, so the list names agents only, each one the roster declares. Unset,
// any sender wakes it.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// KeyWokenBy is the key that lists who may wake an agent.
const KeyWokenBy = "woken_by"

// A WokenBy is the agents one file lets wake an agent. Set is false when
// the file does not say, and any sender wakes it; set and empty, only a
// person does.
type WokenBy struct {
	Names []string
	At    Source
	Set   bool
}

// Allows is whether agent may wake the agent this list is for: any sender
// where the list is unset, else only one it names.
func (w WokenBy) Allows(agent string) bool { return !w.Set || slices.Contains(w.Names, agent) }

// KindWokenBy reads a kind's file, shown as show: its top-level woken_by.
// The names are the roster's, so CheckWokenBy holds them to it once the
// roster is read.
func KindWokenBy(show string, src []byte) (WokenBy, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return WokenBy{}, nil, err
	}
	at := Source{Level: "kind", File: show, Line: lineOf(keyLines(src), KeyWokenBy)}
	w, finds := wokenBy(m, at)
	return w, finds, nil
}

// RosterWokenBy reads skein.toml, shown as show: each agent's woken_by, by
// the agent's name, from [agents] and [[agent]] alike, each name held to
// the agents the roster declares. A name the roster lacks is a finding at
// its line that suggests the nearest, and stays out of the list, so an
// unknown sender never wakes the agent.
func RosterWokenBy(show string, src []byte) (map[string]WokenBy, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	lines := keyLines(src)
	entries := rosterAgents(m)
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.name
	}
	out := map[string]WokenBy{}
	var finds []Finding
	for _, e := range entries {
		at := Source{Level: "agent", File: show, Line: lineOf(lines, e.path+"."+KeyWokenBy)}
		w, f := wokenBy(e.table, at)
		finds = append(finds, f...)
		if !w.Set {
			continue
		}
		w, f = CheckWokenBy(w, names)
		finds = append(finds, f...)
		out[e.name] = w
	}
	return out, finds, nil
}

// A rosterAgent is one agent the roster declares: its name, the key path
// keyLines finds its lines under, and its table.
type rosterAgent struct {
	name, path string
	table      map[string]any
}

// rosterAgents are the agents of m, a roster's tree, from [agents] and
// [[agent]] alike, by name.
func rosterAgents(m map[string]any) []rosterAgent {
	var out []rosterAgent
	if agents, ok := m["agents"].(map[string]any); ok {
		for name, v := range agents {
			if t, ok := v.(map[string]any); ok {
				out = append(out, rosterAgent{name, "agents." + name, t})
			}
		}
	}
	if blocks, ok := m["agent"].([]any); ok {
		for i, b := range blocks {
			t, ok := b.(map[string]any)
			if !ok {
				continue
			}
			if name, ok := t["name"].(string); ok && name != "" {
				out = append(out, rosterAgent{name, fmt.Sprintf("agent[%d]", i), t})
			}
		}
	}
	slices.SortFunc(out, func(a, b rosterAgent) int { return strings.Compare(a.name, b.name) })
	return out
}

// CheckWokenBy holds w's names to the roster's agents: each it lacks is a
// finding that names the nearest it has, and is left out of the list it
// returns.
func CheckWokenBy(w WokenBy, agents []string) (WokenBy, []Finding) {
	if !w.Set {
		return w, nil
	}
	var finds []Finding
	kept := []string{}
	for _, n := range w.Names {
		if slices.Contains(agents, n) {
			kept = append(kept, n)
			continue
		}
		text := fmt.Sprintf("woken_by: %q is no agent on the roster", n)
		if near := nearest.Name(n, agents); near != "" {
			text += fmt.Sprintf("; did you mean %q?", near)
		}
		finds = append(finds, Finding{At: w.At, Key: KeyWokenBy, Text: text})
	}
	w.Names = kept
	return w, finds
}

// wokenBy is table's woken_by, at at: unset, or a list of names. Anything
// else is a finding and reads as set and empty, so only a person wakes the
// agent while the file is wrong.
func wokenBy(table map[string]any, at Source) (WokenBy, []Finding) {
	v, ok := table[KeyWokenBy]
	if !ok {
		return WokenBy{}, nil
	}
	w := WokenBy{Names: []string{}, At: at, Set: true}
	bad := []Finding{{At: at, Key: KeyWokenBy, Text: `woken_by: a list of the agents that may wake this one, such as ["lead"]`}}
	list, ok := v.([]any)
	if !ok {
		return w, bad
	}
	for _, n := range list {
		s, ok := n.(string)
		if !ok || s == "" {
			return WokenBy{Names: []string{}, At: at, Set: true}, bad
		}
		w.Names = append(w.Names, s)
	}
	return w, nil
}
