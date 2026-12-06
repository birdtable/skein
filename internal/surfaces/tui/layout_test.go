package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

func boardRows() [][]string {
	return [][]string{
		{"builder-1", "busy", "#101", "skein/101-fix", "2m"},
		{"builder-2", "parked", "#102", "skein/102-fix", "9m"},
		{"hub", "waiting", "#103", "main", "1m"},
	}
}

func boardModel() *Model {
	m := New(widgets.Look{Plain: true})
	m.SetRows(boardRows())
	return m
}

// Below 60 by 16 the frame is one line naming the minimum; at 80, 120 and 200 columns
// the board keeps the same rows and drops columns in priority order, last first.
//
// What it costs when this fails: a small terminal gets a torn frame, or a wide one
// loses rows, and the person cannot tell which.
func TestWidthBands(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{59, 15}, {59, 40}, {200, 15}} {
		r := uitest.Run(uitest.ModelScreen(boardModel()), size[0], size[1])
		if strings.Count(r.Frame, "\n") != 0 || !strings.Contains(r.Frame, "60x16") {
			t.Errorf("at %dx%d the frame is not one line naming 60x16:\n%s", size[0], size[1], r.Frame)
		}
	}
	uitest.Golden(t, "small", uitest.Run(uitest.ModelScreen(boardModel()), 59, 15).Frame)
	for _, c := range []struct {
		w, h int
		kept []string
	}{
		{60, 16, []string{"agent", "state"}},
		{80, 24, []string{"agent", "state", "ticket"}},
		{120, 40, []string{"agent", "state", "ticket", "branch"}},
		{200, 50, []string{"agent", "state", "ticket", "branch", "idle"}},
	} {
		frame := uitest.Run(uitest.ModelScreen(boardModel()), c.w, c.h).Frame
		for _, col := range boardCols() {
			if has := strings.Contains(frame, col.head); has != slices.Contains(c.kept, col.head) {
				t.Errorf("at %dx%d column %q shown=%v, want %v:\n%s", c.w, c.h, col.head, has, !has, frame)
			}
		}
		for _, row := range boardRows() {
			if strings.Count(frame, row[0]) != 1 {
				t.Errorf("at %dx%d the row %q is not drawn once:\n%s", c.w, c.h, row[0], frame)
			}
		}
	}
}

// A resize in the middle of a screen keeps the selection, drawn on the same row.
//
// What it costs when this fails: a person who widens their terminal loses their place.
func TestResizeKeepsSelection(t *testing.T) {
	t.Parallel()
	m := boardModel()
	s := uitest.ModelScreen(m)
	uitest.Run(s, 200, 50, "j", "l", "l")
	want := keys.Selection{Row: 1, Col: 2}
	if m.Selection() != want {
		t.Fatalf("the selection is %v before the resize, want %v", m.Selection(), want)
	}
	for _, size := range [][2]int{{80, 24}, {60, 16}, {120, 40}} {
		r := uitest.Feed(s, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.Selection() != want {
			t.Errorf("after a resize to %dx%d the selection is %v, want %v", size[0], size[1], m.Selection(), want)
		}
		// the frame is the name, the head, its rule, then the rows: row 1 is line 4
		if strings.Count(r.Frame, "> ") != 1 || !strings.Contains(strings.Split(r.Frame, "\n")[4], "> ") {
			t.Errorf("after a resize to %dx%d the mark left row 1:\n%s", size[0], size[1], r.Frame)
		}
	}
}
