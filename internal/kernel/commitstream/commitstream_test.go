package commitstream

import (
	"maps"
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

// followed is a stream of acme and tidy, and a reader that follows it from
// now.
func followed(t *testing.T) (*Stream, <-chan spec.Moved) {
	t.Helper()
	s := New("skein-database", func() []string { return []string{"acme", "tidy"} })
	now, err := s.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	return s, now
}

// A reader that does not take its commits holds no writer up, and what it
// missed folds into the latest per fleet and table, in order.
//
// What it costs when this fails: a slow page stops the fleet's writes, or
// misses a row that moved.
func TestTheStreamFoldsWhatAReaderThatFallsBehindMissed(t *testing.T) {
	t.Parallel()
	s, now := followed(t)
	slow, err := s.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	s.Moved("acme", tables("events"))
	next(t, now)
	for range 3 * keepMoved { // never waits on slow, which takes nothing meanwhile
		s.Moved("tidy", tables("agent_state"))
		next(t, now)
	}
	s.Moved("acme", tables("agent_state"))
	// the first may already be on its way to slow, unfolded
	got := []string{what(next(t, slow)), what(next(t, slow)), what(next(t, slow))}
	if !slices.Equal(got, []string{"acme/events", "tidy/agent_state", "acme/agent_state"}) {
		t.Errorf("a slow reader got %q, want what it missed folded, oldest first", got)
	}
}

// A reader that comes back with a cursor of this run, within what is kept,
// gets the commits after it.
//
// What it costs when this fails: a page that reconnects misses a row that
// moved while it was away.
func TestTheStreamResumesAReaderFromItsCursor(t *testing.T) {
	t.Parallel()
	s, now := followed(t)
	s.Moved("acme", tables("agent_state", "events"))
	first, second := next(t, now), next(t, now)
	if what(first) != "acme/agent_state" || what(second) != "acme/events" || first.Cursor.Run != s.run || second.Cursor.Seq != first.Cursor.Seq+1 {
		t.Fatalf("from now: %+v then %+v", first, second)
	}
	s.Moved("tidy", tables("agent_state"))
	back, err := s.Follow(t.Context(), first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{what(next(t, back)), what(next(t, back))}
	if !slices.Equal(got, []string{"acme/events", "tidy/agent_state"}) {
		t.Errorf("resumed after %+v with %q", first.Cursor, got)
	}
}

// A cursor older than what is kept, of another run or ahead of this one is
// answered "read each fleet again". Stopping ends every reader and refuses a
// Follow after it.
//
// What it costs when this fails: a view takes a gap for no change, or never
// hears that the program restarted.
func TestTheStreamTellsAReaderItCannotResumeToReadAgain(t *testing.T) {
	t.Parallel()
	s, now := followed(t)
	for range keepMoved + 2 {
		s.Moved("tidy", tables("agent_state"))
		next(t, now)
	}
	s.Moved("acme", tables("agent_state"))
	last := next(t, now).Cursor

	for name, c := range map[string]spec.StreamCursor{
		"older than what is kept": {Run: s.run, Seq: 1},
		"another run":             {Run: "other", Seq: 1},
		"ahead of the run":        {Run: s.run, Seq: last.Seq + 5},
	} {
		again, err := s.Follow(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		a, b := next(t, again), next(t, again)
		if what(a) != "acme/" || what(b) != "tidy/" || a.Cursor != last {
			t.Errorf("%s: %+v then %+v, want each fleet read again at %+v", name, a, b, last)
		}
	}

	s.Stop()
	if _, ok := <-now; ok {
		t.Error("a reader's stream goes on after the stop")
	}
	if _, err := s.Follow(t.Context(), spec.StreamCursor{}); err == nil {
		t.Error("a Follow after the stop was taken")
	}
	s.Moved("acme", tables("agent_state")) // after the stop: nothing to tell, and no panic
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
	s := New("skein-database", func() []string { return []string{"acme"} })
	ctx := t.Context()
	now, err := s.Follow(ctx, spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	stop := func(agent string) spec.Moved {
		return spec.Moved{Table: spec.MovedEvents, Agent: agent, What: spec.SpoolTurnEnd}
	}
	tool := spec.Moved{Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolToolBefore}
	s.Moved("acme", []spec.Moved{tool})
	first := next(t, now)
	slow, err := s.Follow(ctx, first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	s.Moved("acme", []spec.Moved{tool, stop("hub"), tool, stop("builder-2"), tool})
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
	s.Moved("acme", []spec.Moved{begun, late})
	if m := next(t, slow); !m.At.Equal(at) || m.Source != "resume" {
		t.Errorf("folded with one taken in late: %+v, want the newer's time and source", m)
	}
}

// Ledger lines of two machines are two moves in a slow reader's fold, and one
// machine's are one, at the last line's place.
//
// What it costs when this fails: a reader that holds the end of each machine's
// chain is never told that one of them moved, and gives out the end it has.
func TestTheStreamKeepsTheLastLineOfEachMachine(t *testing.T) {
	t.Parallel()
	s, now := followed(t)
	line := func(machine string, seq uint64) spec.Moved {
		return spec.Moved{Table: spec.MovedLedger, What: "watch", Machine: machine, Line: seq}
	}
	s.Moved("acme", tables("events"))
	slow, err := s.Follow(t.Context(), next(t, now).Cursor)
	if err != nil {
		t.Fatal(err)
	}
	s.Moved("acme", []spec.Moved{line("box", 1), line("other", 7), line("box", 2)})
	got := map[string]uint64{}
	for range 2 {
		m := next(t, slow)
		got[m.Machine] = max(got[m.Machine], m.Line)
	}
	if want := map[string]uint64{"box": 2, "other": 7}; !maps.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
}

// A move of the bindings that another writer made is not folded into a later
// one of the Engine's own.
//
// What it costs when this fails: an Engine that falls behind keeps a binding
// another writer has since moved.
func TestAnotherWritersMoveIsNotFoldedAway(t *testing.T) {
	t.Parallel()
	s, now := followed(t)
	slow, err := s.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	moved := func(run string, n uint64) {
		s.Moved("acme", []spec.Moved{{Table: spec.MovedBindings, By: spec.SentWrite{Run: run, Number: n}}})
		next(t, now)
	}
	moved("engine", 1)
	moved("", 0)
	moved("engine", 2)
	moved("engine", 3)
	s.Moved("tidy", tables("agent_state"))
	var got []spec.SentWrite
	for m := next(t, slow); m.Project != "tidy"; m = next(t, slow) {
		got = append(got, m.By)
	}
	if !slices.Contains(got, spec.SentWrite{}) || got[len(got)-1] != (spec.SentWrite{Run: "engine", Number: 3}) {
		t.Errorf("a slow reader got the writers %+v, want the other's kept and the Engine's latest", got)
	}
}
