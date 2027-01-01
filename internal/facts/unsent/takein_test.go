package unsent

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// holding is acme's state folder with an unsent event of session s1 for each
// of ids, its data size bytes.
func holding(t *testing.T, size int, ids ...string) string {
	t.Helper()
	state := isolate.TempDir(t)
	for _, id := range ids {
		if _, err := Hold(state, spec.SpoolEvent{ID: id, Project: "acme", Session: "s1", Kind: "turn.start",
			Data: map[string]any{"prompt": strings.Repeat("x", size)}}); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

// waitingIn is how many events wait in state.
func waitingIn(t *testing.T, state string) int {
	t.Helper()
	n, _, err := Waiting(state)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// idsOf are the ids of puts, in their order.
func idsOf(puts []spec.EventPut) []string {
	var ids []string
	for _, p := range puts {
		ids = append(ids, p.Event.ID)
	}
	return ids
}

// A take-in gives all its events to one put, in their order, and their files
// are there until it answers: where it writes some and fails on the next, the
// written ones' files alone go, and the next take-in gives the rest.
//
// What it costs when this fails: an event is lost with a database that ended
// before its commit, an agent's events are kept out of their order, or each
// event is a transaction of its own.
func TestATakeInIsOnePutAndAFileGoesOnlyOnceItsEventIsWritten(t *testing.T) {
	t.Parallel()
	state := holding(t, 1, "a", "b", "c")
	down := errors.New("no database")
	for _, c := range []struct {
		writes int
		err    error
		given  []string
		left   int
	}{
		{0, down, []string{"a", "b", "c"}, 3},
		{1, down, []string{"a", "b", "c"}, 2},
		{2, nil, []string{"b", "c"}, 0},
	} {
		var given [][]string
		err := TakeIn(state, "acme", func(puts []spec.EventPut) (int, error) {
			given = append(given, idsOf(puts))
			if n := waitingIn(t, state); n != len(puts) {
				t.Errorf("%d files while %d events are being written", n, len(puts))
			}
			return c.writes, c.err
		})
		if !errors.Is(err, c.err) || len(given) != 1 || !slices.Equal(given[0], c.given) {
			t.Errorf("gave %q, %v, want %q in one put and %v", given, err, c.given, c.err)
		}
		if n := waitingIn(t, state); n != c.left {
			t.Errorf("%d files left after %d were written, want %d", n, c.writes, c.left)
		}
	}
}

// An event the record refuses is set aside alone: the ones before and after it
// are written by the same take-in, in their order, and a file that is no
// event holds back none either.
//
// What it costs when this fails: one bad event keeps every later event of its
// fleet out of the record, or takes the others of its take-in with it.
func TestARefusedEventHoldsBackNoneOfItsTakeIn(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"a", "b", "d"} {
		state := holding(t, 1, "a", "b", "c", "d")
		var written []string
		err := TakeIn(state, "acme", func(puts []spec.EventPut) (int, error) {
			if slices.Contains(idsOf(puts), bad) { // all of them or none, as a transaction is
				return 0, spec.ErrRefusedRow
			}
			written = append(written, idsOf(puts)...)
			return len(puts), nil
		})
		want := slices.DeleteFunc([]string{"a", "b", "c", "d"}, func(id string) bool { return id == bad })
		if !errors.Is(err, spec.ErrRefusedRow) || !slices.Equal(written, want) {
			t.Errorf("%s refused: wrote %q, %v, want %q", bad, written, err, want)
		}
		if n := waitingIn(t, state); n != 0 {
			t.Errorf("%s refused: %d events still wait", bad, n)
		}
	}
}

// A put is at most mostTogether events and bytesTogether bytes, an event
// larger than that alone in one, and the take-in gives them all.
//
// What it costs when this fails: a request to the database waits behind a
// whole backlog, or a backlog is more than one message may hold and is never
// taken in.
func TestAPutIsBounded(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		size, events int
		puts         []int
	}{
		"many small":      {1, mostTogether + 3, []int{mostTogether, 3}},
		"a few large":     {bytesTogether * 2 / 5, 5, []int{2, 2, 1}},
		"each over a put": {bytesTogether + 1, 2, []int{1, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var ids []string
			for i := range c.events {
				ids = append(ids, fmt.Sprintf("e%02d", i))
			}
			var puts []int
			var given []string
			err := TakeIn(holding(t, c.size, ids...), "acme", func(some []spec.EventPut) (int, error) {
				puts, given = append(puts, len(some)), append(given, idsOf(some)...)
				return len(some), nil
			})
			if err != nil || !slices.Equal(puts, c.puts) || !slices.Equal(given, ids) {
				t.Errorf("puts of %v events, %q, %v, want %v", puts, given, err, c.puts)
			}
		})
	}
}
