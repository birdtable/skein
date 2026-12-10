package process

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldMachine is the machine's database that reads its own memory.
type heldMachine struct {
	*machineDB
	m spec.DatabaseMemory
}

func (h heldMachine) Footprint(context.Context) (spec.DatabaseMemory, error) { return h.m, nil }

// heldFleet is a fleet's database that reads its own memory, or fails to.
type heldFleet struct {
	FleetDatabase
	m   spec.DatabaseMemory
	err error
}

func (h heldFleet) Footprint(context.Context) (spec.DatabaseMemory, error) { return h.m, h.err }

// filer reads each database's file and log by name; a name it does not
// hold is an error.
type filer map[string][2]int64

func (f filer) Files(name string) (file, wal int64, err error) {
	n, ok := f[name]
	if !ok {
		return 0, 0, errors.New("no such file")
	}
	return n[0], n[1], nil
}

// The engine-run answer says each database the Engine holds open, the
// machine's first and the fleets' by name: its memory by tag, its temporary
// files, its file and its write-ahead log. A value it could not read is nil
// with why, never 0.
//
// What it costs when this fails: a person who sees the Engine take two
// gigabytes can't tell which database holds them, or in what, and a reading
// that failed shows as an empty database.
func TestTheEngineRunSaysWhatEachDatabaseHolds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	f := NewFleets(func() time.Time { return now })
	f.host = "box"
	f.machine = heldMachine{machineDB: &machineDB{}, m: spec.DatabaseMemory{
		Tags: []spec.MemoryTag{{Tag: "BASE_TABLE", Bytes: 300}, {Tag: "ART_INDEX", Bytes: 80, TempBytes: 5}}, TempFiles: 1, TempBytes: 4096,
	}}
	f.dbs["acme"] = heldFleet{m: spec.DatabaseMemory{}}
	f.dbs["tidy"] = heldFleet{err: errors.New("the database is closed")}
	f.dbs["zeta"] = nil
	f.files = filer{"machine": {252, 7}, "fleet-acme": {114, 0}, "fleet-zeta": {9, 1}}
	f.recordsRun(t.Context(), Config{Machine: "box", StartedBy: spec.EngineStartedByHand}, func() time.Time { return now })

	got, err := f.OwnRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, d := range got.Databases {
		names = append(names, d.Name)
	}
	if want := []string{"machine", "fleet-acme", "fleet-tidy", "fleet-zeta"}; !slices.Equal(names, want) {
		t.Fatalf("databases %q, want %q", names, want)
	}
	at := func(i int) spec.EngineDatabase { return got.Databases[i] }
	is := func(p *int64, want int64) bool { return p != nil && *p == want }

	if m := at(0); !is(m.MemoryBytes, 380) || len(m.Memory) != 2 || m.TempFiles == nil || *m.TempFiles != 1 ||
		!is(m.TempBytes, 4096) || !is(m.FileBytes, 252) || !is(m.WALBytes, 7) || len(m.Unread) != 0 {
		t.Errorf("the machine's database read as %+v", m)
	}
	if a := at(1); !is(a.MemoryBytes, 0) || a.Memory == nil || !is(a.FileBytes, 114) || !is(a.WALBytes, 0) || len(a.Unread) != 0 {
		t.Errorf("an empty fleet's database read as %+v, want 0 bytes read, not unread", a)
	}
	if tidy := at(2); tidy.MemoryBytes != nil || tidy.Memory != nil || tidy.TempFiles != nil || tidy.FileBytes != nil ||
		!slices.Equal(tidy.Unread, []string{"memory: the database is closed", "files: no such file"}) {
		t.Errorf("a database read nothing of read as %+v, want each value unread, with why", tidy)
	}
	if z := at(3); z.MemoryBytes != nil || !is(z.FileBytes, 9) || len(z.Unread) != 1 {
		t.Errorf("a database that reads no memory of its own read as %+v", z)
	}

	f.files = nil
	got, err = f.OwnRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if m := got.Databases[0]; m.FileBytes != nil || !slices.Contains(m.Unread, "files: this engine reads no database's files") {
		t.Errorf("with no Filer the machine's database read as %+v", m)
	}
}

// The engine-run answer says the Engine's own Go memory: a heap in use,
// within what the Go runtime took from the system.
//
// What it costs when this fails: the Engine's resident memory can't be
// split between its Go heap and what DuckDB holds.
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
