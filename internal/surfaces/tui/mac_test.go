package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// m on Fleets opens This computer: a row each topic in the order it was read, and a
// topic that could not be read says why and never reads 0. esc goes back to
// Fleets.
//
// What it costs when this fails: a person looking at the machine meets no
// screen, or a disk or a slot shown free where skein could not read it.
func TestThisMacHoldsItsRowsAndNeverReadsUnreadAsZero(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).
		Reading(context.Background(), func(context.Context, bool) World { return fourFleets() }).
		ReadingMac(func(context.Context) []MacRow {
			return []MacRow{
				{Name: "Engine", Text: "running"},
				{Name: "Accounts", Text: "2 accounts", More: []string{"work in use: 93% of its session used, 10% of its week"}, Attn: true},
				{Name: "Disk", Unread: "no volume was named"},
				{Name: "Job slots", Text: "build 2 of 2 free", More: []string{"heavy-test 1 of 1 free", "lint 1 of 1 free", "tests 0 of 2 free, 1 waiting"}},
			}
		}).Showing(fourFleets())
	s := uitest.ModelScreen(m)
	frame := uitest.Run(s, 80, 24, "m").Frame
	uitest.Golden(t, "mac-80", frame)
	if m.Screen() != ScreenMac {
		t.Fatalf("m did not open This computer:\n%s", frame)
	}
	at := strings.Index(frame, "╭─ This computer ─")
	for _, want := range []string{"Engine      running", "Accounts    2", "work in use: 93% of its session used, 10% of its week ", "Disk        unread: no volume was named", "Job slots   build 2 of 2", "│               heavy-test 1", "│               lint 1", "│               tests 0 of 2 free, 1 waiting", "esc  fleets", "$ skein doctor"} {
		i := strings.Index(frame, want)
		if at < 0 || i < at {
			t.Fatalf("%q is missing or out of order in:\n%s", want, frame)
		}
		at = i
	}
	if back := uitest.Run(s, 80, 24, "esc").Frame; m.Screen() != ScreenFleets || !strings.Contains(back, "╭─ Fleets ─") {
		t.Errorf("esc did not return to Fleets:\n%s", back)
	}
}

// This computer opened again keeps one reading going: the one of an earlier opening
// ends when it comes back.
//
// What it costs when this fails: each visit adds a reading of the disk, the
// slots and the accounts every 10 s for as long as the screen is open.
func TestThisMacOpenedAgainReadsOnce(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).
		Reading(context.Background(), func(context.Context, bool) World { return fourFleets() }).
		ReadingMac(func(context.Context) []MacRow { return []MacRow{{Name: "Engine", Text: "running"}} })
	m.openMac()
	m.back()
	m.openMac()
	if m.Update(macTickMsg{opening: 1}) != nil || m.Update(macMsg{opening: 1}) != nil {
		t.Error("the first opening still reads after the second")
	}
	if m.Update(macTickMsg{opening: 2}) == nil {
		t.Error("the opening on show does not read again")
	}
}
