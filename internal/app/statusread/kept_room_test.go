package statusread

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A window read round after round keeps little room past its rows: each
// agent's array is made with an eighth more than the rows it was made for.
//
// What it costs when this fails: append's own growth keeps room for a third
// more rows than an agent's day holds, each 304 bytes, in the Engine for good.
func TestAKeptWindowKeepsLittleRoomPastItsRows(t *testing.T) {
	t.Parallel()
	const agents, day, rounds = 4, 1000, 600
	t0 := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	var rows []spec.SpoolEvent
	add := func(at time.Time) {
		for a := range agents {
			rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%06d", len(rows)), TS: at, Agent: fmt.Sprintf("builder-%d", a)})
		}
	}
	step := 24 * time.Hour / day
	now := t0
	for range day {
		now = now.Add(step)
		add(now)
	}
	k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return sortedRows{rows: &rows} }}
	for range rounds {
		if _, err := k.Split("acme", now.Add(-24*time.Hour), now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(step)
		add(now)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	by := k.held["acme"].by
	if len(by) != agents {
		t.Fatalf("the window holds %d agents, want %d", len(by), agents)
	}
	for agent, kept := range by {
		if len(kept) < day || cap(kept) > len(kept)*5/4 {
			t.Errorf("%s: room for %d rows, %d kept", agent, cap(kept), len(kept))
		}
	}
}
