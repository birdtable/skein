package watch

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// dayOfEvents is a 24 h window of n events of the agents named, round
// robin, each agent in one session, and a recorded question every 5,000.
func dayOfEvents(n int, agents []Agent, to time.Time) []spec.SpoolEvent {
	out := make([]spec.SpoolEvent, n)
	from := to.Add(-24 * time.Hour)
	for i := range out {
		a := agents[i%len(agents)]
		out[i] = spec.SpoolEvent{ID: fmt.Sprintf("r%06d", i), TS: from.Add(time.Duration(i) * 24 * time.Hour / time.Duration(n)), Agent: a.Name, Session: a.Session, Kind: "tool.post"}
		if i%5000 == 0 {
			out[i].Kind, out[i].Data = spec.SpoolGuardDecision, map[string]any{"guard": spec.GuardAskName, "decision": spec.GuardRecord, spec.KeyQuestion: "which way?"}
		}
	}
	return out
}

// BenchmarkAFleetsAssessRound is the assessment of 17 busy agents
// over a day of 100,000 events, as a round of the Engine's worker makes it:
// 30 rows landed and 30 past the window's edge, each agent's own kept from
// the round before as statusread's kept split holds them, then each agent's
// own read.
func BenchmarkAFleetsAssessRound(b *testing.B) { benchAssessRound(b, false) }

// BenchmarkARestartedFleetsAssessRound is the same round where another
// session's rows stand among each agent's own, as in a day with a restart in
// it: its own are no longer one run.
func BenchmarkARestartedFleetsAssessRound(b *testing.B) { benchAssessRound(b, true) }

func benchAssessRound(b *testing.B, restarted bool) {
	b.Helper()
	now := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	var agents []Agent
	for i := range 17 {
		agents = append(agents, Agent{Name: fmt.Sprintf("builder-%d", i), Parent: "hub", State: contract.Working, Session: fmt.Sprintf("s-%d", i), Started: now.Add(-30 * time.Hour)})
	}
	events := dayOfEvents(100000, agents, now)
	th := Thresholds{StallAfter: 20 * time.Minute, WaitAfter: 10 * time.Minute}
	by := map[string][]spec.SpoolEvent{}
	session := func(a Agent, n int) string {
		if restarted && n/len(agents)%1000 < 100 {
			return "s-before"
		}
		return a.Session
	}
	for i, e := range events {
		e.Session = session(agents[i%len(agents)], i)
		by[e.Agent] = append(by[e.Agent], e)
	}
	b.ReportAllocs()
	n := len(events)
	for b.Loop() {
		for range 30 {
			now = now.Add(time.Second)
			a := agents[n%len(agents)]
			by[a.Name] = append(by[a.Name][1:], spec.SpoolEvent{ID: fmt.Sprintf("r%06d", n), TS: now, Agent: a.Name, Session: session(a, n), Kind: "tool.post"})
			n++
		}
		for _, a := range agents {
			_ = Assess(a, by[a.Name], now, th)
		}
	}
}
