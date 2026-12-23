package plan

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// watched runs a Watcher for d in a bubble, each of its rounds taking took,
// while agents' events come every apart, burst at a time, and returns the
// agents each round but the first was woken for.
func watched(t *testing.T, took, d, apart time.Duration, burst int) (wakes [][]string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var mu sync.Mutex
		w := &Watcher{Every: func() time.Duration { return NoFloor }, Gap: Gap,
			Triggers: []Trigger{func(ctx context.Context, ch chan<- Event) {
				for n := 0; ; {
					select {
					case <-ctx.Done():
						return
					case <-time.After(apart):
					}
					for range burst {
						n++
						send(ctx, ch, Event{Agent: fmt.Sprintf("builder-%d", n%100), Why: "changed"})
					}
				}
			}},
			Round: func(_ context.Context, wake Wake) (Plan, error) {
				if len(wake.Agents) > 0 {
					mu.Lock()
					wakes = append(wakes, wake.Agents)
					mu.Unlock()
				}
				<-time.After(took)
				return Plan{}, nil
			}}
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		pass(d)
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return wakes
}

// A round waits for twice as long as the one before it took, five seconds at
// the least and thirty at the most, so rounds that cost much run less often
// and take the turns that ended meanwhile together.
//
// What it costs when this fails: a fleet of 26 agents, where a turn ends every
// few seconds and a round takes 8.5 s, runs its rounds back to back, all day.
func TestALongRoundIsFollowedByALongerGap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		took        time.Duration
		least, most int // the rounds of ten minutes
	}{
		{200 * time.Millisecond, 110, 116}, // each 5.2 s
		{8500 * time.Millisecond, 22, 24},  // each 25.5 s, where a gap of 5 s ran 44
		{time.Minute, 6, 7},                // each 90 s: the gap is thirty at the most
	} {
		if n := len(watched(t, c.took, 10*time.Minute, 500*time.Millisecond, 1)); n < c.least || n > c.most {
			t.Errorf("rounds of %s: %d in ten minutes, want %d to %d", c.took, n, c.least, c.most)
		}
	}
}

// Every event that comes in the gap is the next round's, more of them than
// the triggers' channel holds too.
//
// What it costs when this fails: a busy fleet's round leaves the events the
// channel had no room for, and one more runs for them at once.
func TestTheGapTakesMoreEventsThanTheChannelHolds(t *testing.T) {
	t.Parallel()
	// the first round ends at 9 s and its gap at 27 s: the events come at 15 s
	wakes := watched(t, 9*time.Second, 35*time.Second, 15*time.Second, 60)
	if len(wakes) != 1 || len(wakes[0]) != 60 {
		sizes := make([]int, len(wakes))
		for i, w := range wakes {
			sizes[i] = len(w)
		}
		t.Errorf("the events of 60 agents in one gap woke rounds of %v agents, want one of 60", sizes)
	}
}

// An event of AtOnce ends the gap: the round runs then, with what came
// before it, and an event that is none waits out the gap.
//
// What it costs when this fails: a message to an agent, or the end of its
// stand-down, waits half a minute in a fleet whose rounds are slow.
func TestAnUrgentEventEndsTheGap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		what []string // an event each second from one second into the gap
		want time.Duration
	}{
		{"the first", []string{"sent", "other"}, time.Second},
		{"a later one", []string{"other", "other", "sent"}, 3 * time.Second},
		{"none", []string{"other", "other", "other"}, 6 * Gap},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				var ended time.Time
				got := make(chan time.Duration, 1)
				w := &Watcher{Every: func() time.Duration { return NoFloor }, Gap: Gap,
					AtOnce: func(_ context.Context, e Event) bool { return e.What == "sent" },
					Triggers: []Trigger{func(ctx context.Context, ch chan<- Event) {
						<-time.After(time.Minute) // the first round
						for _, what := range c.what {
							<-time.After(time.Second)
							send(ctx, ch, Event{Agent: "hub", What: what, Why: "changed"})
						}
					}},
					Round: func(_ context.Context, wake Wake) (Plan, error) {
						if len(wake.Agents) > 0 {
							got <- time.Since(ended)
							return Plan{}, nil
						}
						<-time.After(time.Minute)
						ended = time.Now()
						return Plan{}, nil
					}}
				done := make(chan error)
				go func() { done <- w.Run(ctx) }()
				if waited := <-got; waited != c.want {
					t.Errorf("the next round ran %s after the last, want %s", waited, c.want)
				}
				cancel()
				if err := <-done; err != nil {
					t.Error(err)
				}
			})
		})
	}
}
