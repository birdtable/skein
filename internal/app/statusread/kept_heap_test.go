package statusread

import (
	"fmt"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The kept window holds each row once: after a first read and a round past
// it, what the reader keeps live is one copy of each row's own fields, the
// rows split by agent and no second copy of them in the window's order.
// The rows' data, which the Engine's answer decoded, is the rows' own and
// shared by the copy, so the fake's rows are counted before the read.
//
// What it costs when this fails: the Engine's worker keeps a day of events
// twice, 304 bytes a row more, about 15 MB on a fleet of 48,000 events a
// day (a 42-agent fleet's), as it did with watch's own split beside it.
func TestTheKeptWindowHoldsEachRowOnce(t *testing.T) { //nolint:paralleltest // serial: it reads the process's heap, which a test beside it would add to
	const n = 20_000
	t0 := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	rows := make([]spec.SpoolEvent, 0, n+30)
	for i := range n {
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%06d", i), TS: t0.Add(time.Duration(i) * 4 * time.Second), Agent: fmt.Sprintf("builder-%d", i%42), Kind: spec.SpoolToolBefore,
			Data: map[string]any{"tool": "Bash", "target": "go test ./internal/app/statusread"}})
	}
	k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return sortedRows{rows: &rows} }}
	now := rows[n-1].TS
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := k.Split("acme", now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		now = now.Add(time.Second)
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("s%06d", i), TS: now, Agent: "builder-1", Kind: spec.SpoolToolAfter})
	}
	got, err := k.Split("acme", now.Add(-24*time.Hour), now)
	if err != nil || len(got.ByAgent) != 42 {
		t.Fatalf("a round: %d agents, %v", len(got.ByAgent), err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	held := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	one := int64(unsafe.Sizeof(spec.SpoolEvent{})) * (n + 30)
	if held > one*3/2 {
		t.Errorf("the kept window holds %d bytes for %d rows, over one and a half copies of them (%d bytes a copy)", held, n+30, one)
	}
	runtime.KeepAlive(k)
	runtime.KeepAlive(rows)
}
