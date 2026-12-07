package hosting_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
	"github.com/birdtable/skein/internal/plan"
)

// What it costs when this fails: on a full machine a start is lost, or one
// taken back starts when a place frees.
func TestOnOneMachineAHeldStartWaitsForItsPlace(t *testing.T) {
	t.Parallel()
	one := 1
	guards := new(guard.Registry).MustAdd(guard.NameMachine, guard.Machine{Cap: &one})
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	q := &heldfake.Queue{}
	// round plans agents with running of the machine's places taken, and
	// keeps the held starts as the plan leaves them.
	round := func(running int, agents ...plan.Agent) (starts int, rows []spec.HostQueued) {
		t.Helper()
		w := plan.World{Project: "acme", Agents: agents}
		w.Fleet.Machine = running
		p := plan.Make(context.Background(), w, guards, now)
		for _, a := range p.Actions {
			if a.Starts() {
				starts++
			}
		}
		r := loop.HostRoundOf(p)
		r.Machine, r.At = "box", now
		if err := hosting.Hold(context.Background(), q, r); err != nil {
			t.Fatal(err)
		}
		rows, err := q.HeldStarts(context.Background(), "acme", "box")
		if err != nil {
			t.Fatal(err)
		}
		return starts, rows
	}
	asked := plan.Agent{Name: "builder-2"}
	if starts, rows := round(1, asked); starts != 0 || len(rows) != 1 || rows[0].WaitsFor != spec.WaitsForPlace {
		t.Fatalf("full: %d starts, held %+v", starts, rows)
	}
	if starts, rows := round(0, asked); starts != 1 || len(rows) != 0 {
		t.Fatalf("a place freed: %d starts, held %+v", starts, rows)
	}
	if _, rows := round(1, asked); len(rows) != 1 {
		t.Fatalf("full again: held %+v", rows)
	}
	if _, rows := round(1); len(rows) != 0 {
		t.Errorf("withdrawn: held %+v", rows)
	}
	if starts, _ := round(0); starts != 0 {
		t.Errorf("withdrawn, and a place freed: %d starts", starts)
	}
}

// What it costs when this fails: a place frees and a newer start takes it
// from one that has waited longer.
func TestOnOneMachineTheOldestHeldStartTakesTheFreedPlace(t *testing.T) {
	t.Parallel()
	one := 1
	guards := new(guard.Registry).MustAdd(guard.NameMachine, guard.Machine{Cap: &one})
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	q := &heldfake.Queue{}
	// the roster names the newer first, so only the wait puts the older ahead
	w := plan.World{Project: "acme", Agents: []plan.Agent{{Name: "builder-2", Index: 0}, {Name: "builder-3", Index: 1}},
		Since: map[string]time.Time{"builder-2": now.Add(-time.Minute), "builder-3": now.Add(-time.Hour)}}
	round := func(running int) (started, held []string) {
		t.Helper()
		w.Fleet.Machine = running
		p := plan.Make(context.Background(), w, guards, now)
		// each start the round admits goes through the Host's loop, and the
		// hands stand where the launch is
		plan.Apply(context.Background(), p, w.Agents, w.Observed, plan.Deps{
			Host: func(ctx context.Context, a spec.HostAction, _ func(context.Context) (string, error)) (string, error) {
				return hosting.One(ctx, handsDo(func(a spec.HostAction) { started = append(started, a.Agent) }), a)
			}})
		r := loop.HostRoundOf(p)
		r.Machine, r.At = "box", now
		if err := hosting.Hold(context.Background(), q, r); err != nil {
			t.Fatal(err)
		}
		rows, err := q.HeldStarts(context.Background(), "acme", "box")
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range rows {
			held = append(held, h.Agent)
		}
		slices.Sort(held)
		return started, held
	}
	if started, held := round(1); len(started) != 0 || !slices.Equal(held, []string{"builder-2", "builder-3"}) {
		t.Fatalf("full: started %q, held %q", started, held)
	}
	if started, held := round(0); !slices.Equal(started, []string{"builder-3"}) || !slices.Equal(held, []string{"builder-2"}) {
		t.Errorf("one place freed: started %q, held %q", started, held)
	}
}

// handsDo is a machine that runs nothing yet and carries each action to f.
type handsDo func(spec.HostAction)

func (handsDo) Running(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }

func (f handsDo) Carry(_ context.Context, a spec.HostAction) (string, error) {
	f(a)
	return "started", nil
}
