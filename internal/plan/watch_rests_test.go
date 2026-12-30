package plan

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A watch whose first round rests runs none until an event or the floor, and
// one that does not runs one at once, as does a watch asked nothing.
//
// What it costs when this fails: an Engine that a person's one command
// started reads every fleet again though nothing of any was alive; or a fleet
// with something moved waits for its safety round.
func TestAFirstRoundThatRestsWaitsForAnEvent(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rests func(context.Context) bool
		event bool
		want  []string
	}{
		"rests, then an event": {func(context.Context) bool { return true }, true, []string{"changed: hub started", "the safety round"}},
		"rests, then none":     {func(context.Context) bool { return true }, false, []string{"the safety round"}},
		"something moved":      {func(context.Context) bool { return false }, false, []string{"the rounds started", "the safety round"}},
		"asked nothing":        {nil, false, []string{"the rounds started", "the safety round"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				trig := make(chan Event, 1)
				var mu sync.Mutex
				var whys []string
				w := &Watcher{Floor: time.Hour, Rests: c.rests,
					Triggers: []Trigger{func(ctx context.Context, ch chan<- Event) {
						select {
						case <-ctx.Done():
						case e := <-trig:
							send(ctx, ch, e)
						}
					}},
					Round: func(_ context.Context, wake Wake) (Plan, error) {
						mu.Lock()
						defer mu.Unlock()
						whys = append(whys, wake.Why)
						return Plan{}, nil
					}}
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan error)
				go func() { done <- w.Run(ctx) }()
				pass(time.Minute)
				if c.event {
					trig <- Event{Agent: "hub", Why: "changed: hub started"}
				}
				pass(time.Hour + time.Minute)
				cancel()
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				if !slices.Equal(whys, c.want) {
					t.Errorf("the rounds ran for %q, want %q", whys, c.want)
				}
			})
		})
	}
}

// What moved since the Engine stopped is what a round reads, from after the
// stop: a start's line and a session's event, and not a tool call, the
// Engine's own line of its rest, or anything from before.
//
// What it costs when this fails: a session begun while the Engine was down is
// not read as it starts; or each start reads the fleet for the Engine's own
// words.
func TestWhatMovedSinceIsWhatARoundReads(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	line := func(action string, past time.Duration) []spec.LedgerLine {
		return []spec.LedgerLine{{Agent: "hub", Action: action, At: at.Add(past)}}
	}
	event := func(kind string, past time.Duration) []spec.SpoolEvent {
		return []spec.SpoolEvent{{Agent: "hub", Kind: kind, TS: at.Add(past)}}
	}
	for _, c := range []struct {
		name   string
		lines  []spec.LedgerLine
		events []spec.SpoolEvent
		want   string
	}{
		{"a start", line(spec.LedgerStarted, time.Second), nil, "changed: hub started"},
		{"a start before", line(spec.LedgerStarted, 0), nil, ""},
		{"the rest's own line", line(spec.LedgerRested, time.Second), nil, ""},
		{"a session", nil, event(spec.SpoolSessionStart, time.Second), "changed: the session of hub, " + spec.SpoolSessionStart},
		{"a session before", nil, event(spec.SpoolSessionStart, -time.Second), ""},
		{"a tool call", nil, event(spec.SpoolToolBefore, time.Second), ""},
	} {
		if got := MovedAfter(at, c.lines, c.events); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
