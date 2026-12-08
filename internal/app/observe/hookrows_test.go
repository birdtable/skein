package observe

import (
	"context"
	"errors"
	"testing"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The rows say each session's last hook event from a time on, and each of
// a roster's agents' by a past moment, asked up to that moment: a later row
// stands over an earlier one, a row at the same millisecond keeps the first,
// a stranger's row is not the roster's, and rows that could not be read are
// unread.
//
// What it costs when this fails: status shows an agent idle on an old turn's
// end while it works, a past moment shows an event from after it, or a state
// is read while the hook events are unread.
func TestTheRowsSayEachSessionsAndEachAgentsLastHookEvent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	day := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	row := func(session, agent, kind string, at time.Time) spec.LastHook {
		return spec.LastHook{Session: session, Agent: agent, Kind: kind, At: at}
	}
	var rows []spec.LastHook
	var asked []string
	var upTo time.Time
	var fail error
	read := func(_ context.Context, sessions []string, _, to time.Time) ([]spec.LastHook, error) {
		asked, upTo = sessions, to
		return rows, fail
	}
	since := day.Add(-24 * time.Hour)
	held := day.Add(5 * time.Minute)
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
		rows = []spec.LastHook{row("s1", "hub", spool.TurnStart, held), row("s1", "hub", spool.TurnEnd, c.at)}
		got, err := RowHooks(ctx, read, since, []string{"s1"})
		if err != nil || got["s1"] == nil || got["s1"].Kind != c.want || len(asked) != 1 {
			t.Errorf("%s: %+v %v (asked %v), want %s", c.name, got["s1"], err, asked, c.want)
		}
	}

	at := day.Add(7 * time.Minute)
	rows = []spec.LastHook{row("s2", "hub", spool.TurnEnd, day.Add(6*time.Minute)), row("x", "stranger", spool.TurnEnd, day.Add(6*time.Minute))}
	past, err := RowHooksAt(ctx, read, observed.AtQuery{Project: "acme", Agents: []string{"hub"}, From: since, At: at})
	if err != nil || len(past) != 1 || past["hub"].Session != "s2" || !upTo.Equal(at) {
		t.Errorf("a past moment: %+v %v, rows asked up to %s", past, err, upTo)
	}

	if got, err := RowHooks(ctx, read, since, nil); err != nil || got != nil {
		t.Errorf("no sessions: %+v %v, want none", got, err)
	}
	fail = errors.New("the engine did not answer")
	if got, err := RowHooks(ctx, read, since, []string{"s2"}); !errors.Is(err, fail) || got != nil {
		t.Errorf("unread rows: %+v %v, want unread", got, err)
	}
	if got, err := RowHooksAt(ctx, read, observed.AtQuery{Agents: []string{"hub"}, From: since, At: at}); !errors.Is(err, fail) || got != nil {
		t.Errorf("unread rows at a past moment: %+v %v, want unread", got, err)
	}
}
