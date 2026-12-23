package plan

import (
	"context"
	"strings"
	"testing"
	"time"
)

// An agent that goes down at every start: a round each minute restarts it
// at once after its first start, then after a gap that doubles with each
// other start in the window, it is held, its
// lead's finding marked, once it has started Max times in the window, and
// held it stays, round after round, until skein agent start names it.
//
// What it costs when this fails: a start that fails every time is made
// again every round all night, each at the start floor's tokens.
func TestAnAgentThatDiesAtEachStartIsHeldAfterMaxWithGrowingGaps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	crash := 1
	w := World{Project: "acme", Sweep: Sweep{Max: 5, Window: 2 * time.Hour, Gap: time.Minute},
		Agents: []Agent{{Name: "builder-2", Kind: "builder"}}}
	var starts []time.Time
	var held []Action
	for minute := range 60 {
		now := t0.Add(time.Duration(minute) * time.Minute)
		o := Observed{Session: "s-1", Unended: starts}
		if len(starts) > 0 {
			o.Dead, o.Exit = true, &crash
		}
		w.Observed = map[string]Observed{"builder-2": o}
		act := Make(ctx, w, guards(9), now).Actions[0]
		switch {
		case act.Starts():
			starts = append(starts, now)
		case act.Bounded:
			held = append(held, act)
		case !strings.HasPrefix(act.Reason, RestartWaits):
			t.Fatalf("minute %d: %s, %s", minute, act.Do, act.Reason)
		}
	}
	var gaps []time.Duration
	for i := 1; i < len(starts); i++ {
		gaps = append(gaps, starts[i].Sub(starts[i-1]))
	}
	// the round's own minute, then the gap: 1m, 2m, 4m
	if len(starts) != 5 || gaps[0] != time.Minute || gaps[1] != time.Minute || gaps[2] != 2*time.Minute || gaps[3] != 4*time.Minute {
		t.Fatalf("starts %v, gaps %v; want 5 starts, gaps 1m 1m 2m 4m", starts, gaps)
	}
	if len(held) == 0 || !held[0].Told() || held[0].Do != Leave || held[0].Since == nil || !held[0].Since.Equal(starts[4]) ||
		!strings.Contains(held[0].Reason, RestartHeld+" 5 starts in 2h0m0s") || !strings.Contains(held[0].Reason, "skein agent start starts it") {
		t.Fatalf("held: %+v", held)
	}
	for _, h := range held {
		if !h.Since.Equal(*held[0].Since) {
			t.Errorf("one hold, one episode: %v then %v", *held[0].Since, *h.Since)
		}
	}
	w.Agents[0].Named = true
	if act := Make(ctx, w, guards(9), t0.Add(2*time.Hour)).Actions[0]; !act.Starts() {
		t.Errorf("skein agent start names it, and: %s, %s", act.Do, act.Reason)
	}
}
