package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// threeNeeds is fourFleets with three things waiting on a person, in the
// reader's own words, out of order, one with no time.
func threeNeeds() World {
	w := fourFleets()
	w.Fleets[1].NeedsYou, w.Fleets[2].NeedsYou = 2, 1
	w.At = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := w.At.Add(-d); return &t }
	w.Needs = []Need{
		{Fleet: "shop", Agent: "lead", Reason: "waiting on an answer", Since: ago(11 * time.Minute)},
		{Fleet: "acme", Agent: "builder-2", Reason: "its tests job has stalled"},
		{Fleet: "acme", Agent: "hub", Reason: "waiting on a permission prompt", Since: ago(31 * time.Minute)},
	}
	SortNeeds(w.Needs)
	return w
}

// rowsUnder is the n rows below the one that holds head, their blanks folded.
func rowsUnder(frame, head string, n int) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "│ "+head) && i+n < len(lines) {
			var got []string
			for _, r := range lines[i+1 : i+1+n] {
				got = append(got, strings.Join(strings.Fields(strings.Trim(r, "│▌› ")), " "))
			}
			return strings.Join(got, "\n")
		}
	}
	return ""
}

// Fleets opens with what needs you across every fleet, oldest first, each row
// fleet/agent, its reason and its age, the oldest selected, and ↵ on one opens
// its fleet.
//
// What it costs when this fails: a question waits unseen behind the fleet it is
// in.
func TestFleetsListsWhatNeedsYouOldestFirst(t *testing.T) {
	t.Parallel()
	frame := uitest.Run(uitest.ModelScreen(fleetsModel(threeNeeds())), 80, 24).Frame
	uitest.Golden(t, "needs-80", frame)
	want := "acme/hub waiting on a permission prompt 31 min\n" +
		"shop/lead waiting on an answer 11 min\n" +
		"acme/builder-2 its tests job has stalled"
	if got := rowsUnder(frame, "Needs you", 3); got != want {
		t.Errorf("the needs are\n%s\nnot, oldest first,\n%s", got, want)
	}
	if !strings.Contains(frame, "▌› acme/hub") || strings.Count(frame, "▌›") != 1 {
		t.Errorf("the selection did not open on the oldest need:\n%s", frame)
	}
	if f := uitest.Run(uitest.ModelScreen(fleetsModel(threeNeeds())), 80, 24, "down", "enter").Frame; !strings.Contains(tabsLine(f), "[shop]") {
		t.Errorf("enter on shop/lead's need did not open shop:\n%s", f)
	}
}

// ↵ on a need whose agent has no screen here opens its fleet on that need, not
// on the fleet's oldest. TestANeedOpensItsAgentsScreen holds every other need.
//
// What it costs when this fails: a person picks builder-2's stalled job and the
// screen has the hub's row selected, so the next ↵ is on another agent.
func TestEnterOnANeedOpensItsFleetOnThatNeed(t *testing.T) {
	t.Parallel()
	f := uitest.Run(uitest.ModelScreen(fleetsModel(threeNeeds())), 80, 24, "down", "down", "enter").Frame
	if !strings.Contains(tabsLine(f), "[acme") || !strings.Contains(f, "▌› builder-2") || strings.Count(f, "▌›") != 1 {
		t.Errorf("enter on acme/builder-2's need is not on it in acme:\n%s", f)
	}
}

// The selection opens on the oldest need once the counts come, and a person
// who has moved it keeps the row they are on, whatever is read after.
//
// What it costs when this fails: a reading moves the row under a person's ↵.
func TestAReadingMovesNoRowAPersonChose(t *testing.T) {
	t.Parallel()
	first := fourFleets()
	first.Counted = false
	m := fleetsModel(first)
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24)
	m.Showing(threeNeeds())
	if f := uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "▌› acme/hub") {
		t.Errorf("the counts came and the oldest need is not selected:\n%s", f)
	}
	m = fleetsModel(first)
	s = uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "down")
	m.Showing(threeNeeds())
	if f := uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "▌› shop ") {
		t.Errorf("the counts came and moved the selection off shop:\n%s", f)
	}
}

// Fleets says nothing needs you only where every agent was read. With one of a
// fleet's agents read and the rest not, it speaks for the agents read, and with the
// fleets, or all their counts, unread it says it can't tell, with some unread
// it speaks for the others alone, and before the counts come it says nothing.
//
// What it costs when this fails: a person walks away from an agent waiting on
// them, told that nothing is, by a screen that read nothing (R5).
func TestNothingNeedsYouIsSaidOnlyOfWhatWasRead(t *testing.T) {
	t.Parallel()
	const none, some, cant = "Nothing needs you.", "Nothing needs you in the fleets that were read.", "Can't tell what needs you: the fleets weren't read."
	const agents = "Nothing needs you among the agents that were read."
	reading, partly, uncounted, oneAgent := fourFleets(), fourFleets(), fourFleets(), fourFleets()
	oneAgent.Fleets[1].Running, oneAgent.Fleets[1].Unread = 0, 27
	reading.Counted = false
	partly.Fleets[3].Read, partly.Fleets[3].Why = false, "no roster"
	for i := range uncounted.Fleets {
		uncounted.Fleets[i].Read = false
	}
	for _, c := range []struct {
		name string
		w    World
		want string
	}{
		{"every fleet read", fourFleets(), none},
		{"one fleet unread", partly, some},
		{"one of acme's agents read", oneAgent, agents},
		{"every count unread", uncounted, cant},
		{"the fleets unread", World{Counted: true, Unread: "no answer"}, cant},
		{"the fleets unread, before the counts", World{Unread: "no answer"}, cant},
		{"before the counts", reading, ""},
	} {
		f := uitest.Run(uitest.ModelScreen(fleetsModel(c.w)), 80, 24).Frame
		if got := rowsUnder(f, needsHead, 1); got != c.want {
			t.Errorf("%s: Fleets says %q, not %q:\n%s", c.name, got, c.want, f)
		}
	}
}

// A reason too long for the row is cut at its end, and every row keeps its age.
//
// What it costs when this fails: one long reason pushes how long each has
// waited off the screen.
func TestALongReasonKeepsEveryAge(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	w.Needs[1].Reason = "No CPU time for 14 minutes. Nothing waits behind it. Nothing was ended: it or its lead decides."
	f := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 60, 16).Frame
	got := rowsUnder(f, "Needs you", 2)
	if !strings.HasSuffix(strings.Split(got, "\n")[0], " 31 min") || !strings.Contains(got, "\nshop/lead No CPU time") || !strings.HasSuffix(got, "… 11 min") {
		t.Errorf("an age is missing, or more than the reason is cut:\n%s", f)
	}
}

// Fleets that could not be read say why, the cause first and whole, and what
// to run, with no path before either. With the Engine down its own row above
// says both, once.
//
// What it costs when this fails: the line is spent on a folder and the cause is
// off the edge, so a person can't tell what to do.
func TestFleetsUnreadSayTheCauseAndTheFix(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		w    World
		want string
	}{
		{World{Engine: EngineOther, EngineWhy: "skein engine restart", Unread: "door mismatch"},
			"Couldn't read your fleets: the Engine runs another version of skein. Run skein engine restart. This screen then fills in by itself."},
		{World{Engine: EngineDown, EngineWhy: "skein engine start", Unread: "no Engine"},
			"Shown once the Engine is up."},
		{World{Engine: EngineUp, Unread: "the answer was cut short before its last row, so none of it was taken as read"},
			"Couldn't read your fleets: the answer was cut short before its last row, so none of it was taken as read This screen tries again by itself. If it stays like this, run skein doctor."},
	} {
		c.w.Counted = true
		f := uitest.Run(uitest.ModelScreen(fleetsModel(c.w)), 60, 24).Frame
		if n := strings.Count(f, "isn't running"); c.w.Engine == EngineDown && (n != 1 || strings.Contains(f, needsHead)) {
			t.Errorf("the Engine is said to be down %d times, or what needs you is guessed at:\n%s", n, f)
		}
		if got := strings.TrimSpace(strings.ReplaceAll(rowsUnder(f, fleetsTab, 5), "\n", " ")); got != c.want {
			t.Errorf("the fleets unread say\n%q, not\n%q:\n%s", got, c.want, f)
		}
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
	w.Engine, w.Fleets[2].NeedsYou, w.Fleets[2].Down = EngineDown, 1, 1
	frame := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame
	for _, want := range []string{
		"The Engine is down. 10 agents are still open, but every tool call they",
		"acme         28 agents    6 open, tool calls refused",
		"shop         12 agents    4 open, tool calls refused (1 needs you) · 1 down",
		"tidy         3 agents     nothing running",
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("the frame does not say %q:\n%s", want, frame)
		}
	}
}

// A fleet with agents nobody read counts them apart, on its row and its
// overview, and never says that nothing runs.
//
// What it costs when this fails: 27 agents nobody could read look off, and a
// person starts them again or walks away from them (R5).
func TestAgentsNotReadAreCountedApart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		running int
		want    string
	}{{6, "6 running · 22 unread"}, {0, "0 running · 28 unread"}} {
		w := fourFleets()
		w.Fleets[1].Running, w.Fleets[1].Unread = c.running, 28-c.running
		f := uitest.Run(uitest.ModelScreen(fleetsModel(w)), 80, 24).Frame
		if !strings.Contains(f, "acme         28 agents    "+c.want) {
			t.Errorf("acme's row does not say %q:\n%s", c.want, f)
		}
		f = uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).OpenHere().Showing(w)), 80, 24).Frame
		if !strings.Contains(f, "│ "+c.want+" ") || !strings.Contains(f, "of its 28 agents do.") || strings.Contains(f, "None of its") {
			t.Errorf("acme's overview does not say %q, or says that none runs:\n%s", c.want, f)
		}
	}
}

// ↵ on a need of no fleet, a stalled job's, opens This computer, and the key
// bar names the command that checks it.
//
// What it costs when this fails: the bar offers ↵ on a row where it does
// nothing.
func TestANeedOfNoFleetOpensThisComputer(t *testing.T) {
	t.Parallel()
	w := fourFleets()
	w.Needs = []Need{{Fleet: "this computer", Agent: "pid 41", Reason: "its tests job has stalled"}}
	m := fleetsModel(w)
	s := uitest.ModelScreen(m)
	if f := uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "▌› this computer/pid 41") || !strings.HasSuffix(f, "$ skein fleet") {
		t.Errorf("the need is not selected with skein fleet on the bar:\n%s", f)
	}
	if uitest.Run(s, 80, 24, "enter"); m.Screen() != ScreenMac {
		t.Errorf("enter opened screen %d, not This computer", m.Screen())
	}
}

// An age is "just now" under a minute and no longer from a minute on.
//
// What it costs when this fails: an agent idle for minutes reads as one that
// stopped working this moment.
func TestAnAgeIsJustNowOnlyUnderAMinute(t *testing.T) {
	t.Parallel()
	for d, want := range map[time.Duration]string{0: "just now", time.Minute - time.Second: "just now", time.Minute: "1 min"} {
		if got := age(d); got != want {
			t.Errorf("age(%v) = %q, want %q", d, got, want)
		}
	}
}
