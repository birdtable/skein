package ledger

import (
	"strings"
	"testing"
	"time"
)

// GrowthOf counts one project's lines in the span before now, the biggest kinds
// first by action and reason, each with its biggest agents, and leaves out
// other projects', older and future lines. A long reason is cut at 80
// characters so one kind is one kind.
//
// What it costs when this fails: doctor counts another project's lines, or
// names the wrong agent as the one that wrote a loop.
func TestGrowthOfCountsTheLastHourByActionAndReason(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	var lines []Line
	add := func(n int, project, agent, action, reason string, ago time.Duration) {
		for range n {
			lines = append(lines, Line{At: now.Add(-ago), Project: project, Agent: agent, Action: action, Reason: reason})
		}
	}
	add(5, "acme", "a", Closed, "closed: x", 10*time.Minute)
	add(3, "acme", "b", Closed, "closed: x", 10*time.Minute)
	add(2, "acme", "", Watch, "the floor timer", 59*time.Minute)
	add(4, "acme", "a", Started, strings.Repeat("y", 200), time.Minute)
	add(9, "other", "a", Closed, "closed: x", time.Minute)
	add(9, "acme", "a", Closed, "closed: x", 61*time.Minute)
	add(9, "acme", "a", Closed, "closed: x", -time.Minute)
	g := GrowthOf(lines, "acme", now, time.Hour, 2)
	if g.Lines != 14 || len(g.Reason) != 2 {
		t.Fatalf("%+v", g)
	}
	if e := g.Reason[0]; e.Action != Closed || e.Reason != "closed: x" || e.N != 8 || len(e.Agents) != 2 || e.Agents[0] != "a 5" || e.Agents[1] != "b 3" {
		t.Errorf("the biggest kind: %+v", e)
	}
	if e := g.Reason[1]; e.Action != Started || e.N != 4 || len([]rune(e.Reason)) != 80 {
		t.Errorf("the second: %+v", e)
	}
	if g := GrowthOf(nil, "acme", now, time.Hour, 3); g.Lines != 0 || g.Reason != nil {
		t.Errorf("no lines: %+v", g)
	}
}
