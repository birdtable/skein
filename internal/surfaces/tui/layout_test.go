package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// fourFleets is a machine of four fleets, as the registry names them: acme in
// this folder and shop running, two with nothing running, and nothing that
// needs a person.
func fourFleets() World {
	return World{Version: "v0.5.0", Engine: EngineUp, Counted: true, Fleets: []Fleet{
		{Name: "tidy", Agents: 3, Read: true},
		{Name: "acme", Here: true, Agents: 28, Running: 6, Read: true},
		{Name: "shop", Agents: 12, Running: 4, Read: true},
		{Name: "docs", Agents: 1, Read: true},
	}}
}

func fleetsModel(w World) *Model { return New(widgets.Look{Plain: true}).Showing(w) }

// Below 60 by 16 the frame is one line naming the minimum, and at or above it
// the frame fills the terminal, row for row.
//
// What it costs when this fails: a small terminal gets a torn frame, or a big
// one a frame that stops short.
func TestTheFloorAndTheFill(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{59, 15}, {59, 40}, {200, 15}} {
		r := uitest.Run(uitest.ModelScreen(fleetsModel(fourFleets())), size[0], size[1])
		if strings.Count(r.Frame, "\n") != 0 || !strings.Contains(r.Frame, "60x16") {
			t.Errorf("at %dx%d the frame is not one line naming 60x16:\n%s", size[0], size[1], r.Frame)
		}
	}
	uitest.Golden(t, "small", uitest.Run(uitest.ModelScreen(fleetsModel(fourFleets())), 59, 15).Frame)
	for _, size := range [][2]int{{60, 16}, {80, 24}, {120, 40}, {200, 50}} {
		frame := uitest.Run(uitest.ModelScreen(fleetsModel(fourFleets())), size[0], size[1]).Frame
		if rows := strings.Count(frame, "\n") + 1; rows != size[1] {
			t.Errorf("at %dx%d the frame is %d rows:\n%s", size[0], size[1], rows, frame)
		}
	}
}

// The frame is the brand line, the tabs, one panel titled with the screen and
// the key bar. Fleets is lit; only the fleets with something running, needing
// a person or in this folder get a tab, each need a count, and the rest fold
// to +N. The selection opens on this folder's fleet, and the key bar names the
// command that does the same for it, where every key fits beside it.
//
// What it costs when this fails: bare skein opens on a screen that does not
// say where you are, or hides a fleet that needs you behind +N.
func TestTheFrame(t *testing.T) {
	t.Parallel()
	frame := uitest.Run(uitest.ModelScreen(fleetsModel(fourFleets())), 80, 24).Frame
	uitest.Golden(t, "fleets-80", frame)
	lines := strings.Split(frame, "\n")
	if !strings.HasPrefix(lines[0], " :● skein  v0.5.0") || strings.Contains(lines[0], "Engine") {
		t.Errorf("the brand line is %q, not the mark, the name and the version with no Engine while it is up", lines[0])
	}
	if want := " [Fleets] ╎  acme   shop   tidy   docs"; lines[1] != want {
		t.Errorf("the tabs are %q, not %q", lines[1], want)
	}
	if !strings.HasPrefix(lines[2], "╭─ Fleets ─") || !strings.HasPrefix(lines[len(lines)-2], "╰─") {
		t.Errorf("the panel is not titled Fleets, edge to edge:\n%s", frame)
	}
	sel := 0
	for _, l := range lines {
		if strings.Contains(l, "▌›") {
			sel++
			if !strings.Contains(l, "acme") || !strings.Contains(l, "6 running") || !strings.Contains(l, "← this folder") {
				t.Errorf("the selected row is %q, not this folder's fleet with its counts", l)
			}
		}
	}
	if sel != 1 {
		t.Errorf("%d rows are selected, not 1:\n%s", sel, frame)
	}
	foot := lines[len(lines)-1]
	if !strings.Contains(foot, "↵  open") || !strings.Contains(foot, "/  find") || !strings.Contains(foot, "m  this computer") || !strings.Contains(foot, "q  quit") || strings.Contains(foot, "$") {
		t.Errorf("the key bar is %q, not every key, the command dropped for them", foot)
	}
	if low := lines[len(lines)-2]; !strings.HasSuffix(low, " $ skein fleet show --fleet acme ─╯") {
		t.Errorf("the panel's bottom edge is %q, without the command the key bar has no room for", low)
	}
	moved := uitest.Run(uitest.ModelScreen(fleetsModel(fourFleets())), 120, 24, "down").Frame
	if !strings.Contains(moved, "▌› shop") || !strings.Contains(moved, "$ skein fleet show --fleet shop") {
		t.Errorf("down did not move the selection and its command to shop:\n%s", moved)
	}
}

// The Engine is on the brand line only when it is not up, and a fleet's counts
// are "reading" until they come and unread, never 0, where they could not be
// read (R5).
//
// What it costs when this fails: a newcomer meets the word Engine before it
// matters, or a fleet nobody could read shows as nothing running.
func TestTheEngineAndUnreadCounts(t *testing.T) {
	t.Parallel()
	for e, want := range map[Engine]string{
		EngineNeverRan: "", EngineUp: "",
		EngineDown:   "○ Engine down",
		EngineOther:  "○ Engine: another version · skein engine restart",
		EngineUnread: "○ Engine unread",
	} {
		w := fourFleets()
		w.Engine = e
		if e == EngineOther {
			w.EngineWhy = "skein engine restart"
		}
		brand, _, _ := strings.Cut(uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame, "\n")
		if e == EngineOther {
			narrow, _, _ := strings.Cut(uitest.Run(uitest.ModelScreen(fleetsModel(w)), 60, 24).Frame, "\n")
			if !strings.Contains(narrow, "skein  v0.5.0") || !strings.HasSuffix(narrow, "○ Engine: another version") {
				t.Errorf("at 60 the brand line is %q, not the version and the Engine's word whole", narrow)
			}
		}
		if got := strings.Contains(brand, "Engine"); got != (want != "") || (want != "" && !strings.HasSuffix(brand, want)) {
			t.Errorf("engine %d: the brand line is %q, want it to end %q", e, brand, want)
		}
	}
	w := World{Version: "v0.5.0", Engine: EngineUp, Fleets: []Fleet{{Name: "acme", Agents: 2}}}
	if f := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame; !strings.Contains(f, "reading…") {
		t.Errorf("a fleet before its counts is not reading:\n%s", f)
	}
	w.Counted, w.Fleets[0].Why = true, "claude agents --json: exit status 1"
	if f := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame; !strings.Contains(f, "unread: claude agents --json") || strings.Contains(f, "nothing running") {
		t.Errorf("a fleet whose counts were not read is not unread with why:\n%s", f)
	}
	w.Fleets = []Fleet{{Name: "broken", Dir: "~/src/broken", Why: "skein.toml line 3 doesn't read", Detail: "/home/me/src/broken/skein.toml:3: cap: a string given for an integer"}}
	for _, counted := range []bool{false, true} {
		w.Counted = counted
		s := uitest.ModelScreen(fleetsModel(w))
		if f := uitest.Run(s, 62, 24).Frame; !strings.Contains(f, "broken   unread: skein.toml line 3 doesn't read ") || strings.Contains(f, "0 agents") {
			t.Errorf("counts %v: a fleet whose roster was not read counts its agents, or its reason is cut:\n%s", counted, f)
		}
		if f := uitest.Run(s, 120, 24, "enter").Frame; !strings.Contains(f, "/home/me/src/broken/skein.toml:3: cap: a string given for an integer") {
			t.Errorf("counts %v: the fleet's own screen does not say the whole reason:\n%s", counted, f)
		}
	}
}

// A resize keeps the selection on its fleet.
//
// What it costs when this fails: a person who widens their terminal loses their place.
func TestResizeKeepsSelection(t *testing.T) {
	t.Parallel()
	m := fleetsModel(fourFleets())
	s := uitest.ModelScreen(m)
	uitest.Run(s, 200, 50, "down")
	for _, size := range [][2]int{{80, 24}, {60, 16}, {120, 40}} {
		r := uitest.Feed(s, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if strings.Count(r.Frame, "▌›") != 1 || !strings.Contains(r.Frame, "▌› shop") {
			t.Errorf("after a resize to %dx%d the selection left shop:\n%s", size[0], size[1], r.Frame)
		}
	}
}
