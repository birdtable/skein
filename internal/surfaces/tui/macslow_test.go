package tui

import (
	"context"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// What a page reads for itself is read when the page is opened and at no
// reading of the rows: under way it says so, then its lines follow the page's,
// and opening the page again reads it again.
//
// What it costs when this fails: This computer walks whole folders every ten
// seconds while it is open, or a page that is still reading looks finished.
func TestAPageReadsItsSlowLinesOnceOpened(t *testing.T) {
	t.Parallel()
	reads := 0
	rows := func(context.Context) []MacRow {
		return []MacRow{{Name: "Disk", Text: "212 GiB free", Page: &MacPage{Edge: "212 GiB free", Lines: []MacLine{{Text: "watched folders"}}, Meanwhile: []MacLine{{Text: "Measuring each folder…"}},
			Slow: func(context.Context) []MacLine { reads++; return []MacLine{{Text: "3.1 GiB   ~/cache"}} }}}}
	}
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return fourFleets() }).ReadingMac(rows).Showing(fourFleets())
	uitest.Run(uitest.ModelScreen(m), 80, 24, "m")
	m.Update(macMsg{opening: m.macOpening, rows: rows(t.Context())})
	if reads != 0 {
		t.Fatalf("the rows alone read it %d times", reads)
	}
	for want := 1; want <= 2; want++ {
		read := pressed(m)
		if read == nil {
			t.Fatalf("opening the page reads nothing:\n%s", m.View())
		}
		has(t, m.View(), "watched folders", "Measuring each folder…")
		if m.readSlow() != nil {
			t.Error("a reading under way is started again")
		}
		m.Update(read())
		m.Update(macMsg{opening: m.macOpening, rows: rows(t.Context())})
		has(t, m.View(), "watched folders", "3.1 GiB   ~/cache")
		if reads != want {
			t.Errorf("it was read %d times, not %d", reads, want)
		}
		uitest.Run(uitest.ModelScreen(m), 80, 24, "esc")
	}
}
