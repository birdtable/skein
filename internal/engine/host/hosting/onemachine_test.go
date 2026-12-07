package hosting_test

import (
	"context"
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
