package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// macAt draws the app at 100 by 24, opens This Mac with m, and returns the screen.
func macAt(t *testing.T, mac Mac, keys ...string) (*Model, string) {
	t.Helper()
	m := New(widgets.Look{Plain: true}).Reading(context.Background(), func(context.Context, bool) World { return World{Version: "v0.5.0"} })
	m.ReadingMac(func(context.Context) Mac { return mac })
	r := uitest.Run(uitest.ModelScreen(m), 100, 24, append([]string{"m"}, keys...)...)
	return m, r.Frame
}

// m opens This Mac: a row each topic in the design's order, the line over them,
// and the rows that could not be read say so and never read 0. esc returns to the
// Fleets screen.
//
// What it costs when this fails: a person looking at the machine meets a screen that
// is missing, in another order than the design's, or one that shows a disk or a slot
// as free where skein could not read it.
func TestThisMacHoldsItsRowsAndNeverReadsUnreadAsZero(t *testing.T) {
	t.Parallel()
	mac := Mac{Ready: "Ready for skein: claude 2.1.340, 4 fleets.", Rows: []MacRow{
		{Name: "Engine", Text: "keeps skein"},
		{Name: "Accounts", Text: "account-4 in use, 10% of its week"},
		{Name: "Disk", Unread: "no volume was named"},
		{Name: "Job slots", Text: "tests: busy · lint free · build free · 2 spare"},
		{Name: "Data", Text: "1.2 GB · backed up 2 h ago · ledger checked"},
	}}
	m, frame := macAt(t, mac)
	if m.Screen() != ScreenMac {
		t.Fatalf("m did not open This Mac:\n%s", frame)
	}
	at := strings.Index(frame, "This Mac")
	for _, want := range []string{mac.Ready, "Engine  ", "Accounts", "Disk", "Job slots", "Data"} {
		i := strings.Index(frame, want)
		if i < at || i < 0 {
			t.Fatalf("%q is missing or out of order in:\n%s", want, frame)
		}
		at = i
	}
	if !strings.Contains(frame, "unread: no volume was named") || strings.Contains(frame, "0 GiB") {
		t.Errorf("an unread disk is not said as unread:\n%s", frame)
	}
	if !strings.Contains(frame, "skein doctor") || !strings.Contains(frame, "esc  back") {
		t.Errorf("the key bar lacks the command typed for This Mac or the way back:\n%s", frame)
	}
	if m, _ := macAt(t, mac, "esc"); m.Screen() != ScreenFleets {
		t.Errorf("esc did not return to Fleets")
	}
}
