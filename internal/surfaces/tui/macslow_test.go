package tui

import (
	"context"
	"slices"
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

// A page's delete row is chosen only after "Keep everything", which leaves the
// page with nothing run; ↵ on the delete row runs its command, says how it
// ended and reads the page again.
//
// What it costs when this fails: opening the page and pressing ↵ deletes
// folders, or a delete can't be asked for.
func TestAPagesDeleteRunsOnlyWhenChosen(t *testing.T) {
	t.Parallel()
	reads := 0
	page := &MacPage{Edge: "212 GiB free", Slow: func(context.Context) []MacLine {
		reads++
		return []MacLine{{Text: "Keep everything", Keep: true}, {Text: "Delete 2 items in acme", Run: []string{"prune", "--yes"}}}
	}}
	h := &recordingHand{dids: []Did{{OK: true, Says: "pruned, 1 GiB freed"}}}
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return fourFleets() }).
		ReadingMac(func(context.Context) []MacRow { return []MacRow{{Name: "Disk", Page: page}} }).Showing(fourFleets()).Acting(h)
	s := uitest.ModelScreen(m)
	open := func() {
		t.Helper()
		uitest.Run(s, 80, 24, "m")
		m.Update(macMsg{opening: m.macOpening, rows: []MacRow{{Name: "Disk", Page: page}}})
		read := pressed(m)
		if read == nil {
			t.Fatalf("opening the page reads nothing:\n%s", m.View())
		}
		m.Update(read())
	}
	open()
	has(t, m.View(), "▌› Keep everything", "↵  keep everything")
	uitest.Run(s, 80, 24, "enter")
	if len(h.ran) != 0 || m.macPage != "" {
		t.Fatalf("keeping everything ran %q on %q", h.ran, m.macPage)
	}
	uitest.Run(s, 80, 24, "esc")
	open()
	has(t, uitest.Run(s, 80, 24, "down").Frame, "▌› Delete 2 items in acme", "↵  delete")
	run := pressed(m)
	if run == nil {
		t.Fatalf("↵ on the delete runs nothing:\n%s", m.View())
	}
	has(t, m.View(), "Deleting…")
	again := m.Update(run())
	if again == nil {
		t.Fatal("the page is not read again")
	}
	m.Update(again())
	has(t, m.View(), "Pruned, 1 GiB freed", "Keep everything")
	if !slices.Equal(h.ran, []string{"prune --yes"}) || reads != 3 {
		t.Errorf("it ran %q and read %d times", h.ran, reads)
	}
}
