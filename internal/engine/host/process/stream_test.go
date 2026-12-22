package process

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// next is the next commit on moved, or fails t after a while.
func next(t *testing.T, moved <-chan spec.Moved) spec.Moved {
	t.Helper()
	select {
	case m, ok := <-moved:
		if !ok {
			t.Fatal("the stream ended")
		}
		return m
	case <-time.After(10 * time.Second):
		t.Fatal("no commit came")
	}
	return spec.Moved{}
}

// tables is a commit that moved each of names, naming no agent.
func tables(names ...string) []spec.Moved {
	out := make([]spec.Moved, len(names))
	for i, n := range names {
		out[i] = spec.Moved{Table: n}
	}
	return out
}

// what is m without its cursor: "<project>/<table>".
func what(m spec.Moved) string { return m.Project + "/" + m.Table }

// A reader follows the commits after its cursor: from now with none, the
// kept ones after a cursor of this run, and a "read again" of each owned
// fleet for one it can't resume, from another run or past what is kept. A
// reader that does not take its commits holds no writer up, and what it
// missed folds into the latest per fleet and table, in order. Stopping ends
// every reader and refuses a Follow after it.
//
// What it costs when this fails: the view misses a row that moved, misses
// that the engine restarted, or a slow page stops the fleet's writes.
func TestTheStreamHandsEachReaderTheCommitsAfterItsCursor(t *testing.T) {
	t.Parallel()
	s := newStream(func() []string { return []string{"acme", "tidy"} })
	ctx := t.Context()
	now, err := s.Follow(ctx, spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	s.moved("acme", tables("agent_state", "events"))
	first, second := next(t, now), next(t, now)
	if what(first) != "acme/agent_state" || what(second) != "acme/events" || first.Cursor.Run != s.run || second.Cursor.Seq != first.Cursor.Seq+1 {
		t.Fatalf("from now: %+v then %+v", first, second)
	}

	slow, err := s.Follow(ctx, first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 * keepMoved { // never waits on slow, which takes nothing meanwhile
		s.moved("tidy", tables("agent_state"))
		next(t, now)
	}
	s.moved("acme", tables("agent_state"))
	got := []string{what(next(t, slow)), what(next(t, slow)), what(next(t, slow))}
	if !slices.Equal(got, []string{"acme/events", "tidy/agent_state", "acme/agent_state"}) {
		t.Errorf("a slow reader resumed: %q, want what it missed folded, oldest first", got)
	}
	last := next(t, now).Cursor

	for name, c := range map[string]spec.StreamCursor{
		"another run":       {Run: "other", Seq: 1},
		"past what is kept": {Run: s.run, Seq: 1},
		"ahead of the run":  {Run: s.run, Seq: last.Seq + 5},
	} {
		again, err := s.Follow(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		a, b := next(t, again), next(t, again)
		if what(a) != "acme/" || what(b) != "tidy/" || a.Cursor != last {
			t.Errorf("%s: %+v then %+v, want each owned fleet read again at %+v", name, a, b, last)
		}
	}

	s.stop()
	if _, ok := <-now; ok {
		t.Error("a reader's stream goes on after the stop")
	}
	if _, err := s.Follow(ctx, spec.StreamCursor{}); err == nil {
		t.Error("a Follow after the stop was taken")
	}
	s.moved("acme", tables("agent_state")) // after the stop: nothing to tell, and no panic
}

// A commit's moves keep the agent and what each names, and a slow reader's
// fold keeps one for each of them: two agents' stops are two moves, and one
// agent's three tool calls are one.
//
// What it costs when this fails: a worker's watch that fell behind loses
// which agent's session moved, or a turn's end hidden behind a tool call,
// and runs no round for it until the safety round.
func TestTheStreamKeepsTheAgentAndWhatEachMoveNames(t *testing.T) {
	t.Parallel()
	s := newStream(func() []string { return []string{"acme"} })
	ctx := t.Context()
	now, err := s.Follow(ctx, spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	stop := func(agent string) spec.Moved {
		return spec.Moved{Table: spec.MovedEvents, Agent: agent, What: spec.SpoolTurnEnd}
	}
	tool := spec.Moved{Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolToolBefore}
	s.moved("acme", []spec.Moved{tool})
	first := next(t, now)
	slow, err := s.Follow(ctx, first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	s.moved("acme", []spec.Moved{tool, stop("hub"), tool, stop("builder-2"), tool})
	var got []string
	for range 3 {
		m := next(t, slow)
		got = append(got, m.Agent+" "+m.What)
	}
	if want := []string{"hub turn.end", "builder-2 turn.end", "hub tool.before"}; !slices.Equal(got, want) {
		t.Errorf("a slow reader's fold: %q, want %q", got, want)
	}
	if first.Agent != "hub" || first.What != spec.SpoolToolBefore {
		t.Errorf("a move as it came: %+v", first)
	}
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	begun := spec.Moved{Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolSessionStart, At: at, Source: "resume"}
	late := begun
	late.At, late.Source = at.Add(-time.Hour), "startup" // taken in after the newer one
	s.moved("acme", []spec.Moved{begun, late})
	if m := next(t, slow); !m.At.Equal(at) || m.Source != "resume" {
		t.Errorf("folded with one taken in late: %+v, want the newer's time and source", m)
	}
}

// A stale reading is a move on the stream, naming its fleet.
//
// What it costs when this fails: the fleet's worker never hears that a read
// found its reading stale.
func TestAStaleReadingIsAMoveOnTheStream(t *testing.T) {
	t.Parallel()
	f := &Fleets{stream: newStream(func() []string { return nil })}
	moved, err := f.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	f.ReadingStale("acme")
	if m := next(t, moved); what(m) != "acme/"+spec.MovedReading {
		t.Errorf("the move is %+v", m)
	}
}
