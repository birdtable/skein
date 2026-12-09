package plan

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// [sweep] restart: an on-demand agent that went down, by a crash or an exit
// of its own, with live work starts again; one a stop, a park or an asked
// stand-down holds down stays down, and so does one started too lately, one
// with no live work, and every one when the roster turns it off.
func TestASweepRestartsAnOnDemandAgentDownWithLiveWork(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	crash := 137
	od := func(name string, i int) Agent { return Agent{Name: name, Kind: "builder", Index: i, OnDemand: true} }
	asleep, parked, stopped := od("asleep", 4), od("parked", 5), od("stopped", 6)
	asleep.Asleep, parked.Parked, stopped.Stopped = true, true, "stopped by a person"
	live := "its ticket acme#7 is open"
	long := t0.Add(-time.Hour)
	w := World{Project: "acme", Sweep: Sweep{Restart: true, After: 30 * time.Minute},
		Agents: []Agent{od("down", 0), od("died", 1), od("idle", 2), od("asked", 3), asleep, parked, stopped, od("soon", 7)},
		Observed: map[string]Observed{
			"down":    {Live: live, RanAt: long},
			"died":    {Dead: true, Exit: &crash, Session: "s-1", Live: "2 commits not pushed", RanAt: long},
			"idle":    {RanAt: long},
			"asked":   {Live: live, RanAt: long, Ended: EndedAsked},
			"asleep":  {Live: live, RanAt: long},
			"parked":  {Live: live, RanAt: long},
			"stopped": {Live: live, RanAt: long},
			"soon":    {Live: live, RanAt: t0.Add(-time.Minute)},
		}}
	p := Make(ctx, w, guards(9), t0)
	got := actions(p)
	if got != "leave idle, leave asked, leave asleep, leave parked, leave stopped, leave soon, restart died, start down" {
		t.Fatalf("%s", got)
	}
	died, down := p.Actions[6], p.Actions[7]
	if !strings.Contains(down.Reason, "down with live work ("+live+"): [sweep] restart") ||
		!strings.Contains(died.Reason, "2 commits not pushed") || !strings.Contains(died.Reason, "exited 137") {
		t.Errorf("%+v", p.Actions[6:])
	}
	w.Sweep.Restart = false
	if got := actions(Make(ctx, w, guards(9), t0)); strings.Contains(got, "start down") || strings.Contains(got, "restart died") {
		t.Errorf("[sweep] restart = false, and: %s", got)
	}
}

// [sweep] every sets the round when nothing changes, read again before each
// wait: a roster changed from 5m to 2m runs its next round after 2m.
func TestTheSweepEverySetsTheFloorRound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var at []time.Time // the bubble's clock, which only pass moves
		every := 5 * time.Minute
		start := time.Now()
		w := &Watcher{Floor: time.Hour, Every: func() time.Duration { mu.Lock(); defer mu.Unlock(); return every },
			Round: func(context.Context, string) (Plan, error) {
				mu.Lock()
				defer mu.Unlock()
				at = append(at, time.Now())
				every = 2 * time.Minute
				return Plan{}, nil
			}}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		pass(5 * time.Minute)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		var after []time.Duration
		for _, a := range at {
			after = append(after, a.Sub(start))
		}
		if !slices.Equal(after, []time.Duration{0, 2 * time.Minute, 4 * time.Minute}) {
			t.Errorf("rounds at %v, want 0s, 2m, 4m", after)
		}
	})
}
