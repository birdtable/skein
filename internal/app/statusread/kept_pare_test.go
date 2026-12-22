package statusread

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A KeptEvents with a Pare keeps each row as Pare cut it, whether it came
// in the first read or past it in a later round.
//
// What it costs when this fails: the worker keeps every key of a day of
// events for a reader that reads three, and its heap is most of a fleet's
// data again.
func TestAKeptReadKeepsRowsAsPareCutThem(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	var rows []spec.SpoolEvent
	add := func(i int) {
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%03d", i), TS: t0.Add(time.Duration(i) * time.Minute), Agent: "hub", Data: map[string]any{"why": "idle", "payload": "x"}})
	}
	for i := range 5 {
		add(i)
	}
	pare := func(e spec.SpoolEvent) spec.SpoolEvent {
		e.Data = map[string]any{"why": e.Data["why"]}
		return e
	}
	k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return sortedRows{rows: &rows} }, Pare: pare}
	now := t0.Add(5 * time.Minute)
	for _, round := range []string{"first read", "rows past it"} {
		split, err := k.Split("acme", now.Add(-24*time.Hour), now)
		if err != nil || len(split.ByAgent["hub"]) != len(rows) {
			t.Fatalf("%s: %d rows, %v", round, len(split.ByAgent["hub"]), err)
		}
		for _, e := range split.ByAgent["hub"] {
			if _, ok := e.Data["payload"]; ok || e.Data["why"] != "idle" {
				t.Errorf("%s: row %s keeps %v, want only why", round, e.ID, e.Data)
			}
		}
		add(len(rows))
		now = now.Add(time.Minute)
	}
}
