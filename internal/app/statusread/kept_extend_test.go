package statusread

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A round's window is the kept rows themselves, with the rows past them
// added in place, and no copy of the day: an earlier round's window reads
// as it did after a later round adds rows, and takes no append that would
// reach them.
//
// What it costs when this fails: a reader sees rows of a round that came
// after its own, or every round copies a day of rows twice, about 100 MB
// for a big fleet, and the worker spends its CPU in GC.
func TestAnEarlierWindowStaysAsItWasWhenALaterRoundAddsRows(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	var rows []spec.SpoolEvent
	add := func(i int) {
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%03d", i), TS: t0.Add(time.Duration(i) * time.Minute)})
	}
	for i := range 10 {
		add(i)
	}
	k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return sortedRows{rows: &rows} }}
	now := t0.Add(10 * time.Minute)
	if _, err := k.Between("acme", now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	add(10)
	now = now.Add(time.Minute)
	first, err := k.Between("acme", now.Add(-24*time.Hour), now)
	if err != nil || len(first.Events) != 11 || cap(first.Events) != len(first.Events) {
		t.Fatalf("first: %d rows, room for %d, %v", len(first.Events), cap(first.Events), err)
	}
	was := keptIDs(first)
	_ = append(first.Events, spec.SpoolEvent{ID: "x"})
	add(11)
	add(12)
	now = now.Add(2 * time.Minute)
	second, err := k.Between("acme", now.Add(-24*time.Hour), now)
	if err != nil || len(second.Events) != 13 {
		t.Fatalf("second: %d rows, %v", len(second.Events), err)
	}
	if keptIDs(first) != was {
		t.Errorf("the first round's window became %q, was %q", keptIDs(first), was)
	}
	if got := second.Events[11].ID; got != "r011" {
		t.Errorf("a reader's append reached the kept rows: row 11 is %q", got)
	}
}
