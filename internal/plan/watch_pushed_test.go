package plan

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A move starts a round only where the plan reads what moved: a ledger line
// of any action but the watch's own, a guard's answer, a job's slot let go and
// the Engine's keeping; a session's start, end, turn's end or wait; and the Engine's word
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
		{spec.Moved{Table: spec.MovedLedger, What: "job taken"}, ""},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolTurnEnd}, "changed: the session of builder-2, turn.end"},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolSessionEnd}, "changed: the session of builder-2, session.end"},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolToolBefore}, ""},
		{spec.Moved{Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolTurnStart}, ""},
		{spec.Moved{Table: "agent_state"}, ""},
		{spec.Moved{Table: spec.MovedHolds}, ""},
		{spec.Moved{Table: spec.MovedReading}, "a read found the reading stale"},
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
		trigger := Pushed(ctx, follow, "acme", time.Second, nil, nil)
		first := <-streams
		first <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolToolAfter, Cursor: spec.StreamCursor{Run: "r", Seq: 1}}
		first <- spec.Moved{Project: "tidy", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerStarted, Cursor: spec.StreamCursor{Run: "r", Seq: 2}}
		first <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerParked, Cursor: spec.StreamCursor{Run: "r", Seq: 3}}
		close(first)
		ch := make(chan Event, 8)
		go trigger(ctx, ch)
		want := []Event{{Agent: "hub", What: spec.LedgerParked, Why: "changed: hub parked"},
			{Why: "the Engine's stream ended"}, {Why: "the Engine's stream could not be followed: skein-engine is down"}}
		for _, w := range want {
			if got := <-ch; got != w {
				t.Fatalf("fired %+v, want %+v", got, w)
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
			t.Errorf("fired %+v with nothing moved", got)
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
				w := &Watcher{Triggers: []Trigger{Pushed(ctx, follow, "acme", time.Second, nil, nil)}, Gap: Gap,
					Every: func() time.Duration { return c.every },
					Round: func(context.Context, Wake) (Plan, error) { mu.Lock(); rounds++; mu.Unlock(); return Plan{}, nil }}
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

// Another fleet's move frees room on the machine where it closes or parks a
// session, or a session ends; nothing else of another fleet's does.
//
// What it costs when this fails: a start queued on the machine cap waits for
// its safety round after another fleet's agent stood down, or every fleet on
// the machine runs a round for each line another fleet writes.
func TestAnotherFleetsEndFreesRoomAndNothingElseDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		m   spec.Moved
		why string
	}{
		{spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerClosed}, "room freed: acme's hub closed"},
		{spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerParked}, "room freed: acme's hub parked"},
		{spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "builder-2", What: spec.SpoolSessionEnd}, "room freed: acme's builder-2 session.end"},
		{spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerStarted}, ""},
		{spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolTurnEnd}, ""},
		{spec.Moved{Project: "acme", Table: "agent_state", Agent: "hub"}, ""},
		{spec.Moved{Project: "acme"}, ""},
	} {
		why, ok := Frees(c.m)
		if why != c.why || ok != (c.why != "") {
			t.Errorf("%+v: %q %v, want %q", c.m, why, ok, c.why)
		}
	}
}

// Room is the machine's: a fleet whose round queued a start on the machine
// cap, memory or the disk runs its next round within a second of an agent of
// another fleet closing, parking or ending, with no safety round to wait
// for. A fleet that queued nothing there runs none for it, and neither does
// one whose start waits on its own cap, which no other fleet's end frees.
//
// What it costs when this fails: an end in fleet A leaves fleet B's queued
// start waiting for its safety round, or for ever with the safety round off;
// or every fleet on the machine runs a round for each agent that stops
// anywhere.
func TestAnEndInOneFleetWakesAnotherFleetsQueueWithinASecond(t *testing.T) {
	t.Parallel()
	queued := func(guard string) Plan {
		return Plan{Project: "tidy", Actions: []Action{{Agent: "builder", Do: Queued, Guard: guard}}}
	}
	for name, c := range map[string]struct {
		plan Plan
		end  spec.Moved
		woke bool
	}{
		"machine cap, closed": {queued(spec.GuardMachine), spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerClosed}, true},
		"memory, session.end": {queued(spec.GuardMemory), spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolSessionEnd}, true},
		"disk, parked":        {queued(spec.GuardDisk), spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerParked}, true},
		"nothing queued":      {Plan{Project: "tidy"}, spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerClosed}, false},
		"its own cap":         {queued(spec.GuardCap), spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerClosed}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				stream := make(chan spec.Moved)
				follow := func(context.Context, spec.StreamCursor) (<-chan spec.Moved, error) { return stream, nil }
				var waiting atomic.Bool
				rounds := make(chan string, 4)
				w := &Watcher{Triggers: []Trigger{Pushed(ctx, follow, "tidy", time.Second, waiting.Load, nil)}, Gap: Gap,
					Every:  func() time.Duration { return NoFloor },
					Rounds: func(_ string, p Plan, _ error) { waiting.Store(p.OnMachineRoom()) },
					Round: func(_ context.Context, wake Wake) (Plan, error) {
						why := wake.Why
						rounds <- why
						return c.plan, nil
					}}
				go w.Run(ctx)
				<-rounds // the first round, which queued
				pass(time.Hour)
				stream <- c.end
				pass(time.Second) // the bubble's clock: a round taken below ran within it
				select {
				case why := <-rounds:
					if !c.woke {
						t.Fatalf("ran a round for another fleet's end: %q", why)
					}
					if why != mustFree(t, c.end) {
						t.Errorf("round %q after the end, want %q", why, mustFree(t, c.end))
					}
				default:
					if c.woke {
						t.Fatal("no round within a second of another fleet's end, with a start queued on the machine's room")
					}
				}
			})
		})
	}
}

// mustFree is Frees' why for m, which frees room.
func mustFree(t *testing.T, m spec.Moved) string {
	t.Helper()
	why, ok := Frees(m)
	if !ok {
		t.Fatalf("%+v frees nothing", m)
	}
	return why
}

// Every event of the fleet's agents is told as it comes, a tool call among
// them, which starts no round, each close of one and the Engine's word that
// some were lost; another fleet's, any other ledger line and the fleet's own
// event are not.
//
// What it costs when this fails: an agent at work is read for a silence it
// never kept, each of its tool calls runs a round, or the audit counts a
// session skein closed as an end no event told.
func TestAnEventThatStartsNoRoundIsStillHeard(t *testing.T) {
	t.Parallel()
	moves := make(chan spec.Moved, 8)
	moves <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolToolBefore}
	moves <- spec.Moved{Project: "tidy", Table: spec.MovedEvents, Agent: "web", What: spec.SpoolToolBefore}
	moves <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerWatch}
	moves <- spec.Moved{Project: "acme", Table: spec.MovedEvents, What: spec.SpoolSample}
	moves <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "core", What: spec.SpoolTurnEnd}
	moves <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "docs", What: spec.LedgerClosed}
	moves <- spec.Moved{Project: "acme"}
	close(moves)
	var heard []string
	ch := make(chan Event, 8)
	relay(t.Context(), moves, told{project: "acme", heard: func(m spec.Moved) { heard = append(heard, m.Agent+" "+m.What) }}, &spec.StreamCursor{}, ch)
	if want := []string{"hub tool.before", "core turn.end", "docs closed", " "}; !slices.Equal(heard, want) {
		t.Errorf("heard %q, want %q", heard, want)
	}
	if e := <-ch; e.Agent != "core" || len(ch) != 3 { // the close, the loss and the stream's end are the others
		t.Errorf("a round for %+v and %d more, want core's turn and 3", e, len(ch))
	}
}
