package observe

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An Engine row stands only where it is later than the index's event: one at
// the same millisecond, or earlier, keeps the index's, and an index behind
// the spool stays unread whatever the rows say. With no index, a past moment
// asks the rows up to that moment and takes only the roster's agents.
//
// What it costs when this fails: status shows an agent idle on an old turn's
// end while it works, or reads a state while the hook events are unread.
func TestAnEngineRowStandsOnlyWhereItIsLaterThanTheIndexs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	day := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	x, err := index.Open(ctx, isolate.TempDir(t), index.Options{Now: func() time.Time { return day.Add(time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "2026-10-21.jsonl")
	held := day.Add(5 * time.Minute)
	appendEvent(t, path, spool.Event{V: spool.Version, ID: "a", TS: held, Project: "acme", Agent: "hub", Session: "s1", Kind: spool.TurnStart, Src: "hook"})
	row := func(session, agent string, at time.Time) spec.LastHook {
		return spec.LastHook{Session: session, Agent: agent, Kind: spool.TurnEnd, At: at}
	}
	var rows []spec.LastHook
	var upTo time.Time
	hx := indexOf(x)
	hx.Rows = func(_ context.Context, _ []string, _, to time.Time) ([]spec.LastHook, error) {
		upTo = to
		return rows, nil
	}
	since := day.Add(-24 * time.Hour)
	for _, c := range []struct {
		name string
		at   time.Time
		want string
	}{
		{"an older row", held.Add(-time.Minute), spool.TurnStart},
		{"a tie", held, spool.TurnStart},
		{"a tie but for microseconds", held.Add(300 * time.Microsecond), spool.TurnStart},
		{"a later row", held.Add(time.Second), spool.TurnEnd},
	} {
		rows = []spec.LastHook{row("s1", "hub", c.at)}
		got, err := Hooks(ctx, hx, []string{dir}, since, []string{"s1"})
		if err != nil || got["s1"] == nil || got["s1"].Kind != c.want {
			t.Errorf("%s: %+v %v, want %s", c.name, got["s1"], err, c.want)
		}
	}

	at := day.Add(7 * time.Minute)
	rows = []spec.LastHook{row("s2", "hub", day.Add(6*time.Minute)), row("x", "stranger", day.Add(6*time.Minute))}
	past, err := RowHooksAt(ctx, hx.Rows, AtQuery{Project: "acme", Agents: []string{"hub"}, From: since, At: at})
	if err != nil || len(past) != 1 || past["hub"].Session != "s2" || !upTo.Equal(at) {
		t.Errorf("a past moment: %+v, rows asked up to %s", past, upTo)
	}
	if got, err := RowHooks(ctx, hx.Rows, since, []string{"s2"}); err != nil || got["s2"] == nil || got["s2"].Kind != spool.TurnEnd {
		t.Errorf("the rows alone: %+v", got)
	}

	appendEvent(t, path, spool.Event{V: spool.Version, ID: "b", TS: day.Add(10 * time.Minute), Project: "acme", Agent: "hub", Session: "s1", Kind: spool.TurnEnd, Src: "hook"})
	hx.Feed = nil
	rows = []spec.LastHook{row("s1", "hub", day.Add(11*time.Minute))}
	if got, err := Hooks(ctx, hx, []string{dir}, since, []string{"s1"}); !errors.Is(err, ErrHooksBehind) || got != nil {
		t.Errorf("an index behind: %+v %v, want unread", got, err)
	}
}
