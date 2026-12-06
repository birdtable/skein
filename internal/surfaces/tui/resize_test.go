package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The sizes are at or above the 60x16 floor, below which the frame is one line (#2274).
// A resize reaches the model and lays the frame out again: the app is told the size
// the pty gives it, as SIGWINCH does under ssh.
//
// What it costs when this fails: a person who resizes the ssh window keeps a frame
// laid out for the old size.
func TestPtyResizeRelaysOut(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true})
	s := uitest.ModelScreen(m)
	for _, size := range [][2]int{{60, 16}, {100, 24}, {80, 20}} {
		frame := uitest.Feed(s, tea.WindowSizeMsg{Width: size[0], Height: size[1]}).Frame
		if w, h := m.Size(); w != size[0] || h != size[1] {
			t.Fatalf("size after a resize to %dx%d = %dx%d", size[0], size[1], w, h)
		}
		if rows := strings.Count(frame, "\n") + 1; rows != size[1] {
			t.Fatalf("the frame is %d rows after a resize to %d:\n%s", rows, size[1], frame)
		}
	}
}
