//go:build cgo

package store

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// slotRowsAt is a queue and the job that holds its slot, at since.
func slotRowsAt(since time.Time) []spec.RoomHolding {
	row := func(holder string, s spec.RoomSlot) spec.RoomHolding {
		s.Queue = "check"
		return spec.RoomHolding{Machine: "box", Resource: spec.RoomJobSlot, Holder: holder, Amount: 1, Since: since, Slot: s}
	}
	return []spec.RoomHolding{
		row("check", spec.RoomSlot{Number: spec.SlotWaits, ReadSince: since}),
		row("check/0", spec.RoomSlot{Job: "race", PID: 41, Command: "go test"}),
	}
}

// Job slots told again as they are write no row, even with a time finer than
// the database keeps; one that says something else is the one written, and one
// not told is removed.
//
// What it costs when this fails: every look at the slots grows the machine's
// database, though nothing changed.
func TestJobSlotsToldAgainWriteNothing(t *testing.T) {
	t.Parallel()
	w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	var mu sync.Mutex
	told := 0
	w.Announce(func(moved []spec.Moved) {
		mu.Lock()
		defer mu.Unlock()
		for _, m := range moved {
			if m.Table == machineRoomName {
				told++
			}
		}
	})
	show := func(what string, want int, rows ...spec.RoomHolding) {
		t.Helper()
		if err := w.ShowSlots(t.Context(), "box", rows); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if (told > 0) != (want > 0) || told > want {
			t.Errorf("%s: %d rows announced, want %d", what, told, want)
		}
		told = 0
	}
	rows := slotRowsAt(at0(t).Add(1234 * time.Nanosecond))
	show("the first", 2, rows...)
	show("the same again", 0, rows...)
	next := slices.Clone(rows)
	next[1].Slot.PID = 42
	show("another job", 1, next...)
	show("the job over", 1, next[0])
	show("the same again", 0, next[0])
}

// A machine's database stepped by a skein before a slot was a row gets the
// slots' columns, keeps what its agents hold, and holds the slots told after.
//
// What it costs when this fails: a machine set up before this release never
// has a slot's row, since the columns are only in a database made new.
func TestAMachinesRoomWithNoSlotsGetsTheirColumns(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	open := func() *Writer {
		t.Helper()
		w, err := OpenMachineWriter(t.Context(), dirs)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	w := open()
	mem := spec.RoomHolding{Machine: "box", Resource: spec.RoomMemory, Holder: "hub", Project: "acme", Amount: 7, Since: at0(t)}
	if err := w.HoldRoom(t.Context(), mem); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := dirs.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	older := []string{"DELETE FROM " + migrate.Table + " WHERE version >= 6"}
	for _, c := range []string{"queue", "slot", "job", "agent", "kind", "priority", "pid", "command", "read_since", "unread"} {
		older = append(older, "ALTER TABLE "+machineRoomName+" DROP COLUMN "+c)
	}
	raw(t, p, older...)

	w = open()
	rows := slotRowsAt(at0(t))
	if err := w.ShowSlots(t.Context(), "box", rows); err != nil {
		t.Fatal(err)
	}
	got, err := w.RoomHeld(t.Context(), "box")
	if want := []spec.RoomHolding{mem, rows[0], rows[1]}; err != nil || len(got) != 3 {
		t.Fatalf("after the step the machine holds %+v (%v), want %+v", got, err, want)
	}
	for _, want := range []spec.RoomHolding{mem, rows[0], rows[1]} {
		if !slices.ContainsFunc(got, want.Same) {
			t.Errorf("after the step the machine holds %+v, want %+v among them", got, want)
		}
	}
}
