package loop

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A timer runs the next round at its time, for its own agent, with no other
// trigger and the safety round off; an upkeep timer runs its own work and no
// round; and once each has passed nothing runs again.
//
// What it costs when this fails: with no event to move the rounds, a stalled
// agent is never told of, or the machine's prune reads the whole fleet.
func TestATimerRunsTheRoundOfItsAgentAtItsTime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		set := NewTimers()
		set.Set("prune", nil, []spec.Clocked{{Rule: spec.ClockUpkeep, At: start.Add(time.Hour)}})
		var got []string
		say := func(what, why string, agents ...string) {
			got = append(got, what+" "+time.Since(start).String()+" "+why+" ["+strings.Join(agents, " ")+"]")
		}
		w := &plan.Watcher{Triggers: []plan.Trigger{set.Trigger}, Gap: plan.Gap, Every: func() time.Duration { return plan.NoFloor },
			Aside: func(_ context.Context, e plan.Event) bool {
				if e.What == spec.ClockUpkeep {
					say("aside", e.What)
				}
				return e.What == spec.ClockUpkeep
			},
			Round: func(_ context.Context, wake plan.Wake) (plan.Plan, error) {
				say("round", wake.Why, wake.Agents...)
				if stall := start.Add(16 * time.Minute); time.Now().Before(stall) {
					set.Set("watch", nil, []spec.Clocked{{Agent: "builder-2", Rule: spec.ClockSilence, At: stall, Why: "builder-2 stalls"}})
				}
				return plan.Plan{}, nil
			}}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		time.Sleep(24 * time.Hour)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if want := []string{"round 0s the watch started []", "round 16m0s builder-2 stalls [builder-2]", "aside 1h0m0s upkeep []"}; !slices.Equal(got, want) {
			t.Errorf("ran %q, want %q", got, want)
		}
	})
}
