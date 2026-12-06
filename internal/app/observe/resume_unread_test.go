package observe

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
)

// An index whose read fails gives Hooks an unread answer
// naming the read, never ErrHooksBehind, whether Hooks feeds the spool
// first or only checks the index holds it. Here every read of the index
// passes its deadline at once: its context's deadline has passed before
// the read begins, so no read can beat it (B-715: a 1 ns ReadTimeout alone
// arms a timer, and a fast read could finish first). The control, the same
// spool on an index that reads, answers.
//
// What it costs when this fails: under load status says the index is
// behind the hook events, a wrong answer, where the truth is that the index
// could not be read in time.
func TestAFailedResumeReadIsUnread(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	appendEvent(t, filepath.Join(dir, "2026-10-21.jsonl"), spool.Event{V: spool.Version, ID: "a", TS: day.Add(time.Second), Project: "acme",
		Agent: "builder-2", Session: "s1", Kind: spool.TurnStart, Src: "hook"})
	since := day.Add(-24 * time.Hour)
	open := func(read time.Duration) HookIndex {
		x, err := index.Open(ctx, t.TempDir(), index.Options{Now: func() time.Time { return day.Add(time.Hour) }, ReadTimeout: read})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(x.Close)
		return indexOf(x)
	}

	failing := open(time.Nanosecond)
	past, cancel := context.WithDeadline(ctx, day) // a deadline already past: the read loses every time
	defer cancel()
	for name, hx := range map[string]HookIndex{"fed": failing, "checked": {Held: failing.Held, Latest: failing.Latest}} {
		hooks, err := Hooks(past, hx, []string{dir}, since, []string{"s1"})
		switch {
		case errors.Is(err, ErrHooksBehind):
			t.Errorf("%s: a failed read answered that the index is behind: %v", name, err)
		case err == nil || hooks != nil:
			t.Errorf("%s: a failed read answered %v, %v", name, hooks, err)
		case !errors.Is(err, context.DeadlineExceeded):
			t.Errorf("%s: the unread answer does not name the read: %v", name, err)
		case !strings.HasPrefix(err.Error(), "the index: "): // Hooks' words for a call of the index that failed
			t.Errorf("%s: the read failed before it reached the index: %v", name, err)
		}
	}

	if hooks, err := Hooks(ctx, open(0), []string{dir}, since, []string{"s1"}); err != nil || len(hooks) != 1 {
		t.Errorf("an index that reads: %v %v", hooks, err)
	}
}
