package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A fleet's screen lists each agent that runs with its state, at 60, 80 and
// 120 columns, one that needs a person first, with why, and ↵ on one opens it.
// Where the list does not fit, its end says how much is left, and the last row, selected,
// says how much is above.
//
// What it costs when this fails: a person sees "3 running" and not who, or
// never learns there is more below.
func TestTheOverviewListsEachAgentThatRuns(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	ago := func(d time.Duration) *time.Time { at := w.At.Add(-d); return &at }
	w.Fleets[1].Here = true
	w.Fleets[1].Runs = []AtWork{
		{Agent: "hub", State: "waiting on you", Since: ago(31 * time.Minute)},
		{Agent: "builder", State: "idle", Since: ago(2 * time.Minute)},
		{Agent: "reviewer", State: "working", Since: ago(time.Second)},
		{Agent: "steward", State: "starting"},
	}
	for _, n := range []string{"e2e", "writer", "tester", "ranger"} {
		w.Fleets[1].Runs = append(w.Fleets[1].Runs, AtWork{Agent: n, State: "idle"})
	}
	draw := func(width, height int, keys ...string) string {
		return uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), width, height, keys...).Frame
	}
	want := "hub waiting on a permission prompt 31 min\nbuilder idle for 2 min\nreviewer working since just now\nsteward starting"
	for _, width := range []int{60, 80, 120} {
		if f := draw(width, 24); rowsUnder(f, "Running 6", 4) != want {
			t.Errorf("at %d the agents that run are not\n%s\n%s", width, want, f)
		}
	}
	if f := draw(80, 16); !strings.Contains(f, "↓ ") || !strings.Contains(f, " more ") || strings.Contains(f, "Agents …") {
		t.Errorf("the cut end has no mark:\n%s", f)
	}
	end := slices.Repeat([]string{"down"}, 20)
	if f := draw(80, 16, end...); !strings.Contains(f, "↑ ") || !strings.Contains(f, "▌› Settings …") {
		t.Errorf("on the last action the rows above are not counted:\n%s", f)
	}
	w.Fleets[1].Names = []string{"builder"}
	m := New(widgets.Look{Plain: true}).OpenHere().Reading(t.Context(), nil).Opening(&oneAgent{}).Showing(w)
	if uitest.Run(uitest.ModelScreen(m), 80, 24, "down", "down", "enter"); m.Screen() != ScreenAgent || m.one.name != "builder" {
		t.Errorf("↵ on builder opened %v on %q", m.Screen(), m.one.name)
	}
}
