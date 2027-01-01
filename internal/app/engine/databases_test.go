package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein engine says the Engine's own Go memory, then each database it
// holds: its memory, its
// largest tags, its temporary files, its file and its log; of its own memory,
// what is idle, what went back to the system, the next collection's goal and the
// highest heap; a value the
// Engine did not read is said unread with why, never 0, and an Engine that
// sent no databases says it read none.
//
// What it costs when this fails: a person sees the Engine's memory rise and
// can't tell which database holds it, or reads a failed reading as empty.
func TestLookSaysWhatEachDatabaseHolds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }
	n := func(v int64) *int64 { return &v }
	none, two := 0, 2
	run := spec.EngineOwnRun{StartedAt: now, GoMemory: spec.EngineGoMemory{HeapInuse: 120 << 20, Sys: 300 << 20,
		HeapIdle: n(160 << 20), HeapReturned: n(90 << 20), GCGoal: n(130 << 20), HeapHighest: n(280 << 20)}, Databases: []spec.EngineDatabase{
		{Name: "machine", MemoryBytes: n(600 << 20), TempFiles: &two, TempBytes: n(3 << 20), FileBytes: n(252 << 20), WALBytes: n(7 << 20),
			Memory: []spec.MemoryTag{{Tag: "BASE_TABLE", Bytes: 400 << 20}, {Tag: "ART_INDEX", Bytes: 100 << 20}, {Tag: "HASH_TABLE", Bytes: 50 << 20},
				{Tag: "ORDER_BY", Bytes: 30 << 20}, {Tag: "METADATA", Bytes: 20 << 20}}},
		{Name: "fleet-acme", MemoryBytes: n(0), Memory: []spec.MemoryTag{}, TempFiles: &none, TempBytes: n(0), FileBytes: n(114 << 20), WALBytes: n(0)},
		{Name: "fleet-tidy", Unread: []string{"memory: the database is closed", "files: no such file"}},
	}}
	got, err := Look(t.Context(), looks{run: run}, clock)
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(got.Lines(), "\n")
	for _, w := range []string{
		"Memory\n  the Engine's Go heap 120 MiB in use, 300 MiB from the system; each database's is apart\n" +
			"    idle 160 MiB, of it returned to the system 90 MiB · collects next at 130 MiB · highest since it started 280 MiB\nDatabases",
		"  machine        memory 600 MiB · temp 2 files, 3.0 MiB · file 252 MiB, WAL 7.0 MiB",
		"    by tag: base_table 400 MiB, art_index 100 MiB, hash_table 50 MiB, order_by 30 MiB, 1 more",
		"  fleet-acme     memory 0 B · temp none · file 114 MiB, WAL 0 B",
		"  fleet-tidy     memory unread · temp unread · file unread, WAL unread",
		"    unread: memory: the database is closed",
		"    unread: files: no such file",
	} {
		if !strings.Contains(said, w) {
			t.Errorf("missing %q:\n%s", w, said)
		}
	}
	if len(got.Databases) != 3 || got.Databases[2].MemoryBytes != nil || got.GoMemory.Sys != 300<<20 {
		t.Errorf("json databases %+v", got.Databases)
	}
	if got, _ = Look(t.Context(), looks{run: spec.EngineOwnRun{StartedAt: now}}, clock); got.Databases == nil ||
		!strings.Contains(strings.Join(got.Lines(), "\n"), "Databases\n  none read") {
		t.Errorf("an answer with no databases said %q, json %v", got.Lines(), got.Databases)
	}
	if want := "    idle unread, of it returned to the system unread · collects next at unread · highest since it started unread"; !strings.Contains(strings.Join(got.Lines(), "\n"), want) {
		t.Errorf("an Engine that did not say where its idle memory went said %q, want %q", got.Lines(), want)
	}
}
