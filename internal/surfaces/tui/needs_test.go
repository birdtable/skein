package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// threeNeeds is fourFleets with three things waiting on a person, out of
// order, one with no time.
func threeNeeds() World {
	w := fourFleets()
	w.At = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := w.At.Add(-d); return &t }
	w.Needs = []Need{
		{Fleet: "shop", Agent: "lead", Reason: "asks: ship the release notes?", Since: ago(11 * time.Minute)},
		{Fleet: "acme", Agent: "builder-2", Reason: "stalled, no event"},
		{Fleet: "acme", Agent: "hub", Reason: "a permission for Bash(git push)", Since: ago(31 * time.Minute)},
	}
	SortNeeds(w.Needs)
	return w
}

// Fleets opens with what needs you across every fleet, oldest first, each row
// fleet/agent, its reason and its age, and ↵ on one opens its fleet. With
// nothing, one dim line says so, and before the counts are read, nothing does.
//
// What it costs when this fails: a question waits unseen behind the fleet it is
// in, or "Nothing needs you" is said of what nobody read.
func TestFleetsListsWhatNeedsYouOldestFirst(t *testing.T) {
	t.Parallel()
	m := fleetsModel(threeNeeds())
	frame := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
	uitest.Golden(t, "needs-80", frame)
	lines := strings.Split(frame, "\n")
	var got []string
	for i, l := range lines {
		if strings.Contains(l, "Needs you, every fleet") {
			for _, r := range lines[i+1 : i+4] {
				got = append(got, strings.Join(strings.Fields(strings.Trim(r, "│▌› ")), " "))
			}
		}
	}
	want := []string{
		"acme/hub a permission for Bash(git push) 31 min",
		"shop/lead asks: ship the release notes? 11 min",
		"acme/builder-2 stalled, no event",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the needs are\n%s\nnot, oldest first,\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(frame, "▌› acme   28 agents") || strings.Count(frame, "▌›") != 1 {
		t.Errorf("the selection did not open on this folder's fleet below the needs:\n%s", frame)
	}
	s := uitest.ModelScreen(fleetsModel(threeNeeds()))
	uitest.Run(s, 80, 24, "up", "up", "up", "up", "up", "down", "enter")
	if f := uitest.Run(s, 80, 24).Frame; !strings.Contains(tabsLine(f), "[shop]") {
		t.Errorf("enter on shop/lead's need did not open shop:\n%s", f)
	}

	if f := uitest.Run(uitest.ModelScreen(fleetsModel(fourFleets())), 80, 24).Frame; !strings.Contains(f, "Nothing needs you.") {
		t.Errorf("with nothing waiting Fleets does not say so:\n%s", f)
	}
	w := fourFleets()
	w.Counted = false
	if f := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame; strings.Contains(f, "Needs you") {
		t.Errorf("before the counts are read Fleets speaks of needs:\n%s", f)
	}
}

// Fleets says what a fleet is the first time it shows, and not again once the
// person has opened a fleet and come back.
//
// What it costs when this fails: a newcomer meets "fleet" with no word on it,
// or everyone else reads the line every time.
func TestFleetsSaysOnceWhatAFleetIs(t *testing.T) {
	t.Parallel()
	const says = "A fleet is the team of Claude Code agents one skein.toml names."
	s := uitest.ModelScreen(New(widgets.Look{Plain: true}).Showing(fourFleets()))
	if f := uitest.Run(s, 80, 24).Frame; !strings.Contains(f, says) {
		t.Errorf("the first Fleets does not say what a fleet is:\n%s", f)
	}
	if f := uitest.Run(s, 80, 24, "enter", "esc").Frame; strings.Contains(f, says) {
		t.Errorf("Fleets says what a fleet is again:\n%s", f)
	}
}

// While the Engine is down, every fleet with agents open says their tool calls
// are refused, and Fleets says how many are open above them.
//
// What it costs when this fails: a person reads "6 running" while every tool
// call of the six is refused.
func TestTheEngineDownSaysToolCallsAreRefused(t *testing.T) {
	t.Parallel()
	w := fourFleets()
	w.Engine = EngineDown
	frame := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame
	for _, want := range []string{
		"The Engine is down. 10 agents are still open, but every tool",
		"acme   28 agents    6 open, tool calls refused",
		"shop   12 agents    4 open, tool calls refused",
		"tidy   3 agents     nothing running",
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("the frame does not say %q:\n%s", want, frame)
		}
	}
}
