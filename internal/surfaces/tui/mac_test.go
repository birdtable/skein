package tui

import (
	"context"
	"strconv"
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
	for _, want := range []string{"Engine          running", "Accounts        2", "work in use: 93% of its session used, 10% of its week ", "Disk            unread: no volume was named", "Job slots       build 2 of 2", "│                   heavy-test 1", "│                   lint 1", "│                   tests 0 of 2 free, 1 waiting", "esc  back", "$ skein doctor"} {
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

// openingMac is This computer with two rows that open around one that does
// not, the second's page of lines lines.
func openingMac(t *testing.T, lines int) *Model {
	t.Helper()
	long := &MacPage{Edge: "40 agents", Typed: "skein doctor"}
	for i := range lines {
		long.Lines = append(long.Lines, MacLine{Text: "line " + strconv.Itoa(i+1) + "."})
	}
	rows := []MacRow{
		{Name: "Job slots", Text: "tests is full, 1 waiting · the others have room", Page: &MacPage{Edge: "2 of 5 in use, 1 waiting", Typed: "skein job", Lines: []MacLine{
			{Text: "tests   2 of 2 in use", Head: true},
			{Text: "acme/builder-1   42 min, no progress for 20 min   " + strings.Repeat("go test ./... ", 9), Attn: true, Cut: true},
			{Text: "acme/builder-2   waits 2 min, next   task check", Dim: true, Cut: true},
		}}},
		{Name: "Disk", Text: "212 GiB free"},
		{Name: "Permissions", Text: "4 agents run without permission prompts", Page: long},
	}
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return fourFleets() }).
		ReadingMac(func(context.Context) []MacRow { return rows }).Showing(fourFleets())
	return m
}

// A row of This computer that has more to say opens it: the selection is on
// the first such row, ↓ stops on every row, one that opens nothing offering no
// ↵, and ↵ opens its page with
// that page's command, a long command is cut and who runs it is not, and esc
// goes back to the row, then to Fleets.
//
// What it costs when this fails: "1 waiting" names nobody, or esc from a page
// leaves This computer.
func TestARowOfThisComputerOpensItsPage(t *testing.T) {
	t.Parallel()
	m := openingMac(t, 3)
	s := uitest.ModelScreen(m)
	if f := uitest.Run(s, 80, 24, "m").Frame; !strings.Contains(f, "▌› Job slots") || !strings.Contains(f, "↵  open") {
		t.Fatalf("the first row that opens is not selected:\n%s", f)
	}
	f := uitest.Run(s, 80, 24, "enter").Frame
	uitest.Golden(t, "mac-slots-80", f)
	for _, want := range []string{"╭─ This computer › Job slots ─", "2 of 5 in use, 1 waiting", "acme/builder-1   42 min, no progress for 20 min", "acme/builder-2   waits 2 min, next", "esc  back", "$ skein job"} {
		if !strings.Contains(f, want) {
			t.Errorf("the page lacks %q:\n%s", want, f)
		}
	}
	if f = uitest.Run(s, 80, 24, "esc", "down").Frame; !strings.Contains(f, "▌› Disk") || strings.Contains(f, "↵") {
		t.Errorf("down from Job slots is not on Disk, or ↵ is offered on a row that opens nothing:\n%s", f)
	}
	if f = uitest.Run(s, 80, 24, "enter", "down").Frame; !strings.Contains(f, "▌› Permissions") || !strings.Contains(f, "↵  open") {
		t.Errorf("↵ on Disk went somewhere, or down from it is not on Permissions:\n%s", f)
	}
	if f = uitest.Run(s, 80, 24, "enter", "esc").Frame; !strings.Contains(f, "▌› Permissions") {
		t.Errorf("back from a page is not on its row:\n%s", f)
	}
	if uitest.Run(s, 80, 24, "esc"); m.Screen() != ScreenFleets {
		t.Error("esc from the rows does not go to Fleets")
	}
}

// A page longer than the screen moves by a line to its end and no further, and
// a page whose row can no longer be read says so.
//
// What it costs when this fails: agents that run without prompts are below
// the edge with no way to them, or an old reading stays as if it were now.
func TestALongPageMovesToItsEnd(t *testing.T) {
	t.Parallel()
	m := openingMac(t, 30)
	s := uitest.ModelScreen(m)
	if f := uitest.Run(s, 80, 24, "m", "down", "down", "enter").Frame; !strings.Contains(f, "line 1.") || strings.Contains(f, "line 30.") || !strings.Contains(f, "↑↓") {
		t.Fatalf("the page does not open at its start:\n%s", f)
	}
	presses := make([]string, 40)
	for i := range presses {
		presses[i] = "down"
	}
	if f := uitest.Run(s, 80, 24, presses...).Frame; !strings.Contains(f, "line 30.") {
		t.Errorf("the page's end can't be reached:\n%s", f)
	}
	if f := uitest.Run(s, 80, 24, "up").Frame; strings.Contains(f, "line 30.") {
		t.Errorf("the page moved past its end:\n%s", f)
	}
	m.Update(macMsg{opening: 1, rows: []MacRow{{Name: "Permissions", Unread: "no Engine"}}})
	if f := m.View(); !strings.Contains(f, "unread: no Engine") {
		t.Errorf("a page no longer read does not say so:\n%s", f)
	}
}
