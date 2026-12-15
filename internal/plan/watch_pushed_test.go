package plan

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A move starts a round only where the plan reads what moved: a ledger line
// of any action but the watch's own, a guard's answer and the Engine's
// keeping; a session's start, end, turn's end or wait; and the Engine's word
// to read the fleet again. A tool call, a turn's start, a sample and the
// rows a round writes start none, and the round's why names the agent.
//
// What it costs when this fails: an agent at work runs a round for each tool
// call, back to back, as on the ledger's poll; or a stop the plan reads
// waits for the safety round.
func TestAMoveStartsARoundOnlyWhereThePlanReadsIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		m   spec.Moved
		why string
	}{
		{spec.Moved{Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerStarted}, "changed: hub started"},
		{spec.Moved{Table: spec.MovedLedger, Agent: "hub", What: "budget.warned"}, "changed: hub budget.warned"},
		{spec.Moved{Table: spec.MovedLedger, What: "fast-forwarded"}, "changed: the fleet fast-forwarded"},
		{spec.Moved{Table: spec.MovedLedger, What: spec.LedgerWatch}, ""},
		{spec.Moved{Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerDecision}, ""},
		{spec.Moved{Table: spec.MovedLedger, What: spec.LedgerSwept}, ""},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolTurnEnd}, "changed: the session of builder-2, turn.end"},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolSessionEnd}, "changed: the session of builder-2, session.end"},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolToolBefore}, ""},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolTurnStart}, ""},
		{spec.Moved{Table: "agent_state"}, ""},
		{spec.Moved{Table: "holds"}, ""},
		{spec.Moved{}, "the Engine: read the whole fleet again"},
	} {
		why, ok := Reads(c.m)
		if why != c.why || ok != (c.why != "") {
			t.Errorf("%+v: %q %v, want %q", c.m, why, ok, c.why)
		}
	}
}

// The trigger follows the stream from when it is made, fires for a move of
// its own fleet that the plan reads and for nothing else, fires when the
// stream ends or can't be followed, and follows it again from the last
// cursor it was handed.
//
// What it costs when this fails: a line that lands during the first round
// runs none, another fleet's agents run this fleet's rounds, or an Engine
// restart leaves the watch deaf until the safety round.
func TestTheWatchFollowsTheEnginesStreamAndFollowsItAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var afters []spec.StreamCursor
		streams := make(chan chan spec.Moved, 3)
		follow := func(_ context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
			afters = append(afters, after)
			if len(afters) == 2 {
				return nil, errors.New("skein-engine is down")
			}
			s := make(chan spec.Moved, 8)
			streams <- s
			return s, nil
		}
		trigger := Pushed(ctx, follow, "acme", time.Second)
		first := <-streams
		first <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolToolAfter, Cursor: spec.StreamCursor{Run: "r", Seq: 1}}
		first <- spec.Moved{Project: "tidy", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerStarted, Cursor: spec.StreamCursor{Run: "r", Seq: 2}}
		first <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerParked, Cursor: spec.StreamCursor{Run: "r", Seq: 3}}
		close(first)
		ch := make(chan string, 8)
		go trigger(ctx, ch)
		want := []string{"changed: hub parked", "the Engine's stream ended", "the Engine's stream could not be followed: skein-engine is down"}
		for _, w := range want {
			if got := <-ch; got != w {
				t.Fatalf("fired %q, want %q", got, w)
			}
		}
		<-streams
		synctest.Wait()
		at := spec.StreamCursor{Run: "r", Seq: 3}
		if len(afters) != 3 || afters[0] != (spec.StreamCursor{}) || afters[1] != at || afters[2] != at {
			t.Errorf("followed after %+v, want from now, then twice from %+v", afters, at)
		}
		select {
		case got := <-ch:
			t.Errorf("fired %q with nothing moved", got)
		default:
		}
	})
}

// A fleet whose agents only work, calling tools and writing the guards'
// answers, runs no round between two safety rounds, and with the safety
// round off it runs none after the first.
//
// What it costs when this fails: an idle fleet's worker runs a round each
// time an agent calls a tool, as on the ledger's poll, a round every few
// seconds for the whole fleet.
func TestAFleetWhereNothingMovesRunsNoRoundBetweenSafetyRounds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		every time.Duration
		want  int
	}{
		"every 10m": {10 * time.Minute, 3},
		"off":       {NoFloor, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				stream := make(chan spec.Moved)
				follow := func(context.Context, spec.StreamCursor) (<-chan spec.Moved, error) { return stream, nil }
				var mu sync.Mutex
				rounds := 0
				w := &Watcher{Triggers: []Trigger{Pushed(ctx, follow, "acme", time.Second)}, Gap: Gap,
					Every: func() time.Duration { return c.every },
					Round: func(context.Context, string) (Plan, error) { mu.Lock(); rounds++; mu.Unlock(); return Plan{}, nil }}
				done := make(chan error)
				go func() { done <- w.Run(ctx) }()
				for i := range 25 * 60 / 5 { // 25 minutes of an agent at work, a move every 5 s
					what := []string{spec.SpoolToolBefore, spec.SpoolToolAfter, spec.SpoolTurnStart}[i%3]
					stream <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: what}
					stream <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerDecision}
					stream <- spec.Moved{Project: "acme", Table: "agent_state", Agent: "hub"}
					pass(5 * time.Second)
				}
				cancel()
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				if rounds != c.want {
					t.Errorf("%d rounds in 25 minutes, want %d: the first and the safety rounds", rounds, c.want)
				}
			})
		})
	}
}
