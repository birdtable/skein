package ledger

import (
	"fmt"
	"sort"
	"time"
)

// A Growth is what runs.jsonl gained in a span: the lines, and the biggest
// kinds of them (#417).
type Growth struct {
	Lines  int           `json:"lines"`
	Reason []GrowthEntry `json:"byReason"`
}

// A GrowthEntry is one kind of line, by its action and its reason, with how
// many there were and the agents that wrote most of them.
type GrowthEntry struct {
	Action string   `json:"action"`
	Reason string   `json:"reason"`
	N      int      `json:"n"`
	Agents []string `json:"agents,omitempty"`
}

// GrowthOf is the lines of project in the hour before now, the biggest kinds
// first (at most top of them), each with up to three agents that wrote most of
// it, most first. The reason is the line's own words up to 80 characters.
func GrowthOf(lines []Line, project string, now time.Time, span time.Duration, top int) Growth {
	type key struct{ action, reason string }
	count := map[key]int{}
	byAgent := map[key]map[string]int{}
	var g Growth
	for _, l := range lines {
		if l.Project != project || l.At.Before(now.Add(-span)) || l.At.After(now) {
			continue
		}
		g.Lines++
		r := l.Reason
		if len([]rune(r)) > 80 {
			r = string([]rune(r)[:80])
		}
		k := key{l.Action, r}
		count[k]++
		if l.Agent != "" {
			if byAgent[k] == nil {
				byAgent[k] = map[string]int{}
			}
			byAgent[k][l.Agent]++
		}
	}
	keys := make([]key, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if count[keys[i]] != count[keys[j]] {
			return count[keys[i]] > count[keys[j]]
		}
		return keys[i].action+keys[i].reason < keys[j].action+keys[j].reason
	})
	for _, k := range keys[:min(top, len(keys))] {
		e := GrowthEntry{Action: k.action, Reason: k.reason, N: count[k]}
		agents := make([]string, 0, len(byAgent[k]))
		for a := range byAgent[k] {
			agents = append(agents, a)
		}
		sort.Slice(agents, func(i, j int) bool {
			if byAgent[k][agents[i]] != byAgent[k][agents[j]] {
				return byAgent[k][agents[i]] > byAgent[k][agents[j]]
			}
			return agents[i] < agents[j]
		})
		for _, a := range agents[:min(3, len(agents))] {
			e.Agents = append(e.Agents, fmt.Sprintf("%s %d", a, byAgent[k][a]))
		}
		g.Reason = append(g.Reason, e)
	}
	return g
}
