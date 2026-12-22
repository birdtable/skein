package tmux

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"
)

// The session host starts broken out of skein's job and at the system's
// ordinary priority (PriorityReset), so the psmux server it brings up outlives
// the worker. Where that priority cannot be held, as on Unix from a caller
// whose nice is not 0, it starts again at the caller's own, breakaway kept;
// where no job in the chain allows breakaway it says so plainly and nothing
// else is tried.
//
// What it costs when this fails: every agent session dies when the worker's
// call ends and on skein down, or a start the system could hold is refused, or
// a refused breakaway is reported as some inner error nobody can act on.
func TestTheSessionHostStartBreaksAwayAndResetsItsPriority(t *testing.T) {
	t.Parallel()

	var seen []proc.Detached
	record := func(d proc.Detached) { seen = append(seen, d) }

	seen = nil
	held := func(d proc.Detached) (proc.Tree, error) { record(d); return proc.Tree{}, nil }
	if _, err := startBrokenAway(held, proc.Detached{Breakaway: true, Priority: proc.PriorityReset}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !seen[0].Breakaway || seen[0].Priority != proc.PriorityReset {
		t.Errorf("a held start tried %+v, want one broken-away start at the ordinary priority", seen)
	}

	seen = nil
	retry := func(d proc.Detached) (proc.Tree, error) {
		record(d)
		if d.Priority == proc.PriorityReset {
			return proc.Tree{}, fmt.Errorf("the caller's nice is 9: %w", proc.ErrNotHeld)
		}
		return proc.Tree{}, nil
	}
	if _, err := startBrokenAway(retry, proc.Detached{Breakaway: true, Priority: proc.PriorityReset}); err != nil {
		t.Fatal(err)
	}
	var tried []proc.Priority
	for _, d := range seen {
		tried = append(tried, d.Priority)
		if !d.Breakaway {
			t.Errorf("a priority retry dropped breakaway: %+v", d)
		}
	}
	if want := []proc.Priority{proc.PriorityReset, proc.PriorityNormal}; !slices.Equal(tried, want) {
		t.Errorf("an unheld priority tried %v, want %v", tried, want)
	}

	seen = nil
	refuse := func(d proc.Detached) (proc.Tree, error) {
		record(d)
		return proc.Tree{}, fmt.Errorf("the worker's job: %w", proc.ErrNoBreakaway)
	}
	_, err := startBrokenAway(refuse, proc.Detached{Breakaway: true, Priority: proc.PriorityReset})
	if !errors.Is(err, proc.ErrNoBreakaway) || !strings.Contains(err.Error(), "could not start outside skein's job") {
		t.Errorf("a refused breakaway said %v, want a clear error wrapping ErrNoBreakaway", err)
	}
	if len(seen) != 1 {
		t.Errorf("a refused breakaway was retried %d times, want none", len(seen)-1)
	}

	seen = nil
	boom := errors.New("boom")
	if _, err := startBrokenAway(func(d proc.Detached) (proc.Tree, error) { record(d); return proc.Tree{}, boom }, proc.Detached{Breakaway: true, Priority: proc.PriorityReset}); !errors.Is(err, boom) || len(seen) != 1 {
		t.Errorf("a plain error gave %v after %d starts, want it through after one", err, len(seen))
	}
}
