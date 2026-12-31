package hosting

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An account's rows are written again only when what they say changes, and
// an account that can't be read keeps its windows as last read.
//
// What it costs when this fails: the rows are rewritten each minute of a quiet
// hour, or an unread account reads as unused and takes starts it has no room
// for.
func TestAccountRowsChangeOnlyWhenTheReadingDoes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	read, reset, pct := now, now.Add(time.Hour), 40.0
	sight := spec.SwitcherSight{Rows: []spec.SwitcherRow{{Label: "one", SessionPct: &pct, SessionReset: &reset, ReadAt: &read}}}
	first := AccountRows("box", sight, false, nil, now, time.Hour)
	if err := spec.CheckAccountWindows("box", first); err != nil {
		t.Fatal(err)
	}
	if len(first) != 3 || first[1].Window != spec.WindowFiveHour || *first[1].UsedPct != pct || first[2].UsedPct != nil {
		t.Fatalf("rows = %+v", first)
	}
	later := now.Add(time.Minute)
	drifted := reset.Add(time.Second)
	sight.Rows[0].ReadAt, sight.Rows[0].SessionReset = &later, &drifted
	again := AccountRows("box", sight, false, first, later, time.Hour)
	for i := range again {
		if !again[i].Same(first[i]) {
			t.Errorf("row %d changed with nothing to say: %+v, was %+v", i, again[i], first[i])
		}
	}
	unread := AccountRows("box", spec.SwitcherSight{}, true, first, later, time.Hour)
	if len(unread) != 3 || unread[0].Unread == "" || !unread[0].ReadSince.IsZero() || !unread[1].Same(first[1]) {
		t.Errorf("unread rows = %+v", unread)
	}
	old := AccountRows("box", sight, false, first, later.Add(2*time.Hour), time.Hour)
	if old[0].Unread == "" || *old[1].UsedPct != pct {
		t.Errorf("old rows = %+v", old)
	}
	if gone := AccountRows("box", spec.SwitcherSight{}, false, first, later, time.Hour); len(gone) != 0 {
		t.Errorf("an account the switcher no longer has keeps %+v", gone)
	}
}
