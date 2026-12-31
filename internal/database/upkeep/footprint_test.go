package upkeep

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// weighed is a database that reads its own memory, or fails to.
type weighed struct {
	m   spec.DatabaseMemory
	err error
}

func (weighed) Close() error { return nil }

func (w weighed) Footprint(context.Context) (spec.DatabaseMemory, error) { return w.m, w.err }

// Each held database is read in its program's order: its memory by tag, its
// temporary files, its file and its write-ahead log. A value that could not
// be read is nil with why, never 0.
//
// What it costs when this fails: a person who sees the Engine take two
// gigabytes can't tell which database holds them, or in what, and a reading
// that failed shows as an empty database.
func TestTheFootprintsSayWhatEachDatabaseHolds(t *testing.T) {
	t.Parallel()
	h := held{
		{Name: "machine", DB: weighed{m: spec.DatabaseMemory{
			Tags: []spec.MemoryTag{{Tag: "BASE_TABLE", Bytes: 300}, {Tag: "ART_INDEX", Bytes: 80, TempBytes: 5}}, TempFiles: 1, TempBytes: 4096,
		}}},
		{Name: "fleet-acme", DB: weighed{}},
		{Name: "fleet-tidy", DB: weighed{err: errors.New("the database is closed")}},
		{Name: "fleet-zeta"},
	}
	k := &Keeper{Disk: disk{files: map[string][2]int64{"machine": {252, 7}, "fleet-acme": {114, 0}, "fleet-zeta": {9, 1}}}}
	got := k.Footprints(t.Context(), h)
	names := []string{}
	for _, d := range got {
		names = append(names, d.Name)
	}
	if want := []string{"machine", "fleet-acme", "fleet-tidy", "fleet-zeta"}; !slices.Equal(names, want) {
		t.Fatalf("databases %q, want %q", names, want)
	}
	at := func(i int) spec.EngineDatabase { return got[i] }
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

	if m := (&Keeper{}).Footprints(t.Context(), h)[0]; m.FileBytes != nil || !slices.Contains(m.Unread, "files: this engine reads no database's files") {
		t.Errorf("with no Disk the machine's database read as %+v", m)
	}
}
