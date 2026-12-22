package loop

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/config"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/watch"
)

// An Engine started again while the rules wait sets every timer from its
// first reading of the record, and each fires at the time it would have
// with no restart: the clocks date from the sessions, the events, the notes
// and the last start, never from when the timer was set.
//
// What it costs when this fails: each restart of the Engine, as every
// install is, begins an idle agent's timeout or a stall's 15 minutes again.
func TestAStartedEngineSetsTheTimersAgainFromTheRecord(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		idler := plan.Agent{Name: "builder-1", Kind: "builder", Parent: "hub", Effective: config.Effective{IdleTimeout: "45m"}}
		down := plan.Agent{Name: "builder-2", Kind: "builder", Parent: "hub", OnDemand: true}
		w := plan.World{Project: "acme", Agents: []plan.Agent{idler, down}, Sweep: plan.Sweep{Restart: true, After: 30 * time.Minute},
			Observed: map[string]plan.Observed{
				"builder-1": {Held: true, State: statecontract.Idle, IdleSince: began},
				"builder-2": {Live: "1 commit not pushed", RanAt: began},
			}}
		event := func(agent, kind string, data map[string]any) spec.SpoolEvent {
			return spec.SpoolEvent{TS: began, Agent: agent, Session: "s", Kind: kind, Data: data}
		}
		watched := []struct {
			a  watch.Agent
			ev []spec.SpoolEvent
		}{
			{watch.Agent{Name: "builder-1", Parent: "hub", State: statecontract.Idle, IdleSince: began, Held: 1, HeldSince: began}, nil},
			{watch.Agent{Name: "builder-3", Session: "s", State: statecontract.Working}, []spec.SpoolEvent{event("builder-3", spec.SpoolToolBefore, nil)}},
			{watch.Agent{Name: "builder-4", Session: "s", State: statecontract.WaitingOnYou}, []spec.SpoolEvent{event("builder-4", spec.SpoolAttention, map[string]any{"why": "permission"})}},
			{watch.Agent{Name: "builder-5", Session: "s", State: statecontract.Idle}, []spec.SpoolEvent{event("builder-5", spec.SpoolTurnStart, nil), event("builder-5", spec.SpoolTurnError, map[string]any{"error": "server_error", "why": "server_error"})}},
		}
		// read is an Engine's first whole reading: the same record, at its own now.
		read := func(set *Timers) {
			now := time.Now()
			set.Set("plan", nil, plan.Make(context.Background(), w, nil, now).Clocks())
			var clocks []spec.Clocked
			for _, x := range watched {
				clocks = append(append(clocks, watch.Clocks(x.a, x.ev, now, watch.Defaults)...), watch.IdleClocks(x.a, 30*time.Minute, 20*time.Minute, now)...)
			}
			set.Set("watch", nil, clocks)
		}

		first, f := NewTimers(), &fired{start: began}
		ctx, stop := context.WithCancel(context.Background())
		stopped := make(chan struct{})
		go func() { defer close(stopped); first.Run(ctx, f.fire) }()
		read(first)
		time.Sleep(time.Minute)
		stop()
		<-stopped
		f.want(t, "before the restart")

		second, g := running(t)
		g.start = began
		read(second)
		time.Sleep(time.Hour)
		g.want(t, "after the restart",
			"builder-5 continue 2m0s", "builder-1 note 5m0s", "builder-4 wait 10m0s", "builder-3 silence 15m0s",
			"builder-1 quiet 20m0s", "builder-1 quiet 30m0s", "builder-2 restart 30m0s", "builder-1 stand_down 45m0s")
	})
}
