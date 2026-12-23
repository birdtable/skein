package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein engine says the Engine and each process it started by footprint
// beside RSS, a worker's Go heap where it told it and "not told" where it
// did not, a fleet's loop inside the Engine with no figure of its own, and
// the door's calls by route and asker; a value the system
// would not give is unread, never 0.
//
// What it costs when this fails: a person reads the Engine's RSS, which
// counts memory freed and not taken back, as what it holds, and can't tell
// which command is asking the door.
func TestLookSaysTheProcessesAndWhoAsksTheDoor(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.Local)
	n := func(v int64) *int64 { return &v }
	run := spec.EngineOwnRun{StartedAt: now,
		Processes: []spec.EngineProcess{
			{Role: spec.ProcessEngine, PID: 100, RSS: n(2076 << 20), Footprint: n(402 << 20), GoHeapInuse: n(120 << 20), GoSys: n(300 << 20)},
			{Role: spec.ProcessChild, PID: 200, Name: "skein", RSS: n(300 << 20), Footprint: n(90 << 20), GoHeapInuse: n(30 << 20), GoSys: n(60 << 20)},
			{Role: spec.ProcessChild, PID: 300, Name: "skein", Unread: []string{"footprint: not permitted"}},
			{Role: spec.ProcessLoop, PID: 100, Fleet: "acme"},
		},
		Routes: []spec.EngineRoute{
			{Route: "POST /usage", Asker: "skein status", Calls: 40, CallsMinute: 12, MeanMS: 3.14, MaxMS: 40, P50MS: 2, P99MS: 38.5},
			{Route: "POST /usage", Asker: "skein hook claude", Calls: 2, CallsMinute: 0, MeanMS: 1, MaxMS: 2, P50MS: 1, P99MS: 2},
		}}
	got, err := Look(t.Context(), looks{run: run}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(got.Lines(), "\n")
	for _, w := range []string{
		"Processes\n  engine             pid 100    footprint 402 MiB · RSS 2.0 GiB · Go heap 120 MiB, 300 MiB from the system",
		"  child skein        pid 200    footprint 90 MiB · RSS 300 MiB · Go heap 30 MiB, 60 MiB from the system",
		"  child skein        pid 300    footprint unread · RSS unread · Go heap not told",
		"    unread: footprint: not permitted",
		"  loop acme          in the Engine, its memory in the Engine's\n",
		"Door calls\n  POST /usage                  skein status               12 a minute (40 in all) · mean 3.1 ms, median 2.0 ms, p99 38.5 ms, longest 40.0 ms",
		"  POST /usage                  skein hook claude          0 a minute (2 in all) · mean 1.0 ms, median 1.0 ms, p99 2.0 ms, longest 2.0 ms",
	} {
		if !strings.Contains(said, w) {
			t.Errorf("missing %q:\n%s", w, said)
		}
	}
	if len(got.Processes) != 4 || len(got.Routes) != 2 {
		t.Errorf("--json: %d processes, %d routes", len(got.Processes), len(got.Routes))
	}
	none, err := Look(t.Context(), looks{run: spec.EngineOwnRun{StartedAt: now}}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if none.Processes == nil || none.Routes == nil {
		t.Errorf("an Engine that sent none gives null in --json: %v %v", none.Processes, none.Routes)
	}
}
