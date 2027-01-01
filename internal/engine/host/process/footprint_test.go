package process

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// footprinted is an Upkeep that reads each database it is handed by name.
type footprinted struct{ Upkeep }

func (footprinted) Footprints(_ context.Context, held spec.HeldDatabases) []spec.EngineDatabase {
	var out []spec.EngineDatabase
	held.WhileOpen(func(all []spec.HeldDatabase) {
		for _, h := range all {
			out = append(out, spec.EngineDatabase{Name: h.Name})
		}
	})
	return out
}

// The engine-run answer says each database the Engine holds open, the
// machine's first and the fleets' by name, and an Engine that keeps none in
// shape says an empty list, never a missing key.
//
// What it costs when this fails: a person who sees the Engine take two
// gigabytes can't tell which database holds them.
func TestTheEngineRunSaysWhatEachDatabaseHolds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	f := NewFleets(func() time.Time { return now })
	f.host = "box"
	f.machine = &machineDB{}
	f.dbs["tidy"], f.dbs["acme"] = nil, nil
	f.recordsRun(t.Context(), Config{Machine: "box", StartedBy: spec.EngineStartedByHand}, func() time.Time { return now })
	for keep, want := range map[Upkeep][]string{nil: {}, footprinted{}: {"machine", "fleet-acme", "fleet-tidy"}} {
		f.upkeep = keep
		got, err := f.OwnRun(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, d := range got.Databases {
			names = append(names, d.Name)
		}
		if got.Databases == nil || !slices.Equal(names, want) {
			t.Errorf("with %T: databases %q (nil %v), want %q", keep, names, got.Databases == nil, want)
		}
	}
}

// The engine-run answer says the Engine's own Go memory: a heap in use,
// within what the Go runtime took from the system, what of the rest is idle
// and went back, the next collection's goal and the highest heap.
//
// What it costs when this fails: the Engine's resident memory can't be
// split between its Go heap and what DuckDB holds, nor memory Go kept told
// from memory the system still counts.
func TestTheEngineRunSaysItsGoMemory(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	f := NewFleets(func() time.Time { return now })
	f.machine, f.host = &machineDB{}, "box"
	f.recordsRun(t.Context(), Config{Machine: "box", StartedBy: spec.EngineStartedByHand}, func() time.Time { return now })
	got, err := f.OwnRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.GoMemory.HeapInuse <= 0 || got.GoMemory.Sys < got.GoMemory.HeapInuse {
		t.Errorf("the Engine's Go memory read %+v, want a heap in use within what it took from the system", got.GoMemory)
	}
	g := got.GoMemory
	if g.HeapIdle == nil || g.HeapReturned == nil || g.GCGoal == nil || g.HeapHighest == nil {
		t.Fatalf("the Engine's Go memory leaves a figure unsaid: %+v", g)
	}
	if *g.HeapReturned > *g.HeapIdle || *g.HeapHighest != g.HeapInuse+*g.HeapIdle || *g.HeapHighest > g.Sys || *g.GCGoal <= 0 {
		t.Errorf("idle %d, returned %d, goal %d, highest %d beside %d in use of %d: want returned within idle, and the highest the two together",
			*g.HeapIdle, *g.HeapReturned, *g.GCGoal, *g.HeapHighest, g.HeapInuse, g.Sys)
	}
}

// The engine-run answer carries the processes the Engine reads: its own
// row takes the Engine's Go memory, and a worker's row is left as it was
// read, since its Go memory is its own to tell.
//
// What it costs when this fails: the Engine's row says a worker's heap,
// or none, and the Engine's resident size can't be put beside its
// footprint.
func TestTheEngineRunSaysTheProcessesItReads(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	f := NewFleets(func() time.Time { return now })
	f.host = "box"
	f.machine = &machineDB{}
	f.recordsRun(t.Context(), Config{Machine: "box", StartedBy: spec.EngineStartedByHand}, func() time.Time { return now })
	got, err := f.OwnRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Processes == nil || len(got.Processes) != 0 {
		t.Errorf("with no reader the processes are %v, want an empty list", got.Processes)
	}
	f.procs = func() []spec.EngineProcess {
		return []spec.EngineProcess{{Role: spec.ProcessEngine, PID: 1}, {Role: spec.ProcessChild, PID: 2}}
	}
	got, err = f.OwnRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e, w := got.Processes[0], got.Processes[1]
	if e.GoHeapInuse == nil || e.GoSys == nil || *e.GoHeapInuse <= 0 || *e.GoSys < *e.GoHeapInuse {
		t.Errorf("the Engine's row has no Go memory: %+v", e)
	}
	if w.GoHeapInuse != nil || w.GoSys != nil {
		t.Errorf("a worker's row takes the Engine's Go memory: %+v", w)
	}
}
