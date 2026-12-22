package plan

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// A due a caller adds to the plan after it is made, a stall the watch
// finds once stall_after has passed, runs the next round at its time and
// names it, with no trigger and the safety round an hour off; once it has
// passed, the rounds wait for the safety round again.
//
// What it costs when this fails: with no event to move the rounds, a stalled
// agent is told at the next safety round, a minute or more late, or never
// where the safety round is off.
func TestADueAddedAfterThePlanRunsTheRoundAtItsTime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		stall := time.Now().Add(16 * time.Minute)
		var mu sync.Mutex
		var whys []string
		w := &Watcher{Floor: time.Hour,
			Round: func(_ context.Context, wake Wake) (Plan, error) {
				why := wake.Why
				mu.Lock()
				defer mu.Unlock()
				whys = append(whys, why)
				var p Plan
				if time.Now().Before(stall) {
					p.AddDue(Due{At: stall, Why: "builder-2 reaches stall_after with no event"})
				}
				return p, nil
			}}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		synctest.Wait()
		pass(15 * time.Minute)
		mu.Lock()
		if len(whys) != 1 {
			t.Errorf("a round before the stall's time: %q", whys)
		}
		mu.Unlock()
		pass(2 * time.Minute)
		pass(30 * time.Minute)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if got := strings.Join(whys, "; "); got != "the watch started; builder-2 reaches stall_after with no event" {
			t.Errorf("rounds %s, want the start and the stall's round alone", got)
		}
	})
}
