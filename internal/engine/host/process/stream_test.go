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
	s.moved("acme", []string{"agent_state", "events"})
	first, second := next(t, now), next(t, now)
	if what(first) != "acme/agent_state" || what(second) != "acme/events" || first.Cursor.Run != s.run || second.Cursor.Seq != first.Cursor.Seq+1 {
		t.Fatalf("from now: %+v then %+v", first, second)
	}

	slow, err := s.Follow(ctx, first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 * keepMoved { // never waits on slow, which takes nothing meanwhile
		s.moved("tidy", []string{"agent_state"})
		next(t, now)
	}
	s.moved("acme", []string{"agent_state"})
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
	s.moved("acme", []string{"agent_state"}) // after the stop: nothing to tell, and no panic
}
