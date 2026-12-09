package statusread

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each stalled slot is one line: its queue and slot, who holds it with what,
// how long its run has used no CPU time and since when, in skein job's
// words, how many wait behind it, and that nothing was ended. No slot is no
// line.
//
// What it costs when this fails: a heavy run hung at no CPU time holds the
// slot for hours while status shows every agent as fine.
func TestStatusSaysEachStalledSlot(t *testing.T) {
	t.Parallel()
	last := time.Date(2026, 12, 9, 2, 18, 0, 0, time.UTC)
	got := StalledLines([]spec.StalledSlot{{
		Holder: spec.SlotHolder{Slot: 1, Project: "acme", Agent: "builder-2", Command: "go test ./...", Progress: last},
		Queue:  "heavy-test", Quiet: 42*time.Minute + 20*time.Second, Waiting: 2,
	}})
	want := []string{"heavy-test slot 1, held by acme/builder-2 (go test ./...): stalled 42m, no CPU time since 02:18Z; 2 waiting behind it; nothing was ended: it or its lead decides"}
	if !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
	if got := StalledLines(nil); len(got) != 0 {
		t.Errorf("no stalled slot gave %q", got)
	}
}

// A holder that could not be read, and slots that could not be read at all,
// are each said unread, never stalled.
//
// What it costs when this fails: status calls a run it could not read
// stalled, or says nothing of it.
func TestStatusSaysAnUnreadSlotUnread(t *testing.T) {
	t.Parallel()
	got := UnreadSlotLines([]spec.UnreadSlot{{Queue: "heavy-test", Slot: 1, Why: "its holder's note could not be read"}}, "permission denied")
	want := []string{
		"the job slots: permission denied, so whether a run stalls is unread",
		"heavy-test slot 1: its holder's note could not be read, so whether its run stalls is unread",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}
