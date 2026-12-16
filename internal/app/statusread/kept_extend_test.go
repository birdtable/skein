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
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%03d", i), TS: t0.Add(time.Duration(i) * time.Minute), Agent: "hub"})
	}
	for i := range 10 {
		add(i)
	}
	k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return sortedRows{rows: &rows} }}
	now := t0.Add(10 * time.Minute)
	if _, err := k.Split("acme", now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	add(10)
	now = now.Add(time.Minute)
	split, err := k.Split("acme", now.Add(-24*time.Hour), now)
	first := split.ByAgent["hub"]
	if err != nil || len(first) != 11 || cap(first) != len(first) {
		t.Fatalf("first: %d rows, room for %d, %v", len(first), cap(first), err)
	}
	was := splitIDs(split.ByAgent)
	_ = append(first, spec.SpoolEvent{ID: "x"})
	add(11)
	add(12)
	now = now.Add(2 * time.Minute)
	split2, err := k.Split("acme", now.Add(-24*time.Hour), now)
	second := split2.ByAgent["hub"]
	if err != nil || len(second) != 13 {
		t.Fatalf("second: %d rows, %v", len(second), err)
	}
	if got := splitIDs(split.ByAgent); got["hub"] != was["hub"] {
		t.Errorf("the first round's window became %q, was %q", got["hub"], was["hub"])
	}
	if got := second[11].ID; got != "r011" {
		t.Errorf("a reader's append reached the kept rows: row 11 is %q", got)
	}
	// a read that extends the window another read kept since copies it: the
	// window that read handed out stays as it was
	k.mu.Lock()
	prev := k.held["acme"]
	k.mu.Unlock()
	add(13)
	third, err := k.Split("acme", now.Add(-24*time.Hour), now.Add(time.Minute))
	if err != nil || len(third.ByAgent["hub"]) != 14 {
		t.Fatalf("third: %d rows, %v", len(third.ByAgent["hub"]), err)
	}
	stale := k.extend("acme", prev, now.Add(-24*time.Hour), now.Add(time.Minute), []spec.SpoolEvent{{ID: "y", TS: now.Add(time.Minute), Agent: "hub"}})
	if got := third.ByAgent["hub"][13].ID; got != "r013" || stale["hub"][13].ID != "y" {
		t.Errorf("a stale extend reached a window handed out: row 13 is %q, the stale window's %q", got, stale["hub"][13].ID)
	}
}
