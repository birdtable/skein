package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// treeModel is the app on the Agents screen of acme, whose agents are roster,
// with a need of tester's and one of api-fixer-1's.
func treeModel(roster Roster) *Model {
	w := fourFleets()
	w.At = at(10).Add(0)
	w.Needs = []Need{{Fleet: "acme", Agent: "tester", Reason: "asks which port to use", Since: at(-2)}, {Fleet: "acme", Agent: "api-fixer-1", Reason: "the account is at its limit"}}
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(w).Reading(context.Background(), nil).
		Picking(func(context.Context, string) Roster { return roster })
	m.update(rosterMsg{}) // no roster of another fleet is taken
	m.openAgents("acme")
	m.seeRoster(roster)
	return m
}

// The overview's Agents row opens the fleet's agents as a tree by who leads
// whom: each with its state, in the four words a person sees, and the one fact
// that matters for it, on the agent that has needed them longest.
//
// What it costs when this fails: a person looking for an agent reads a list
// with no order, or takes one nobody read for one that is off.
func TestTheAgentsRowOpensTheTreeByLead(t *testing.T) {
	t.Parallel()
	m, asked := startModel(acmeRoster())
	uitest.Run(uitest.ModelScreen(m), 80, 24, "down", "down", "enter")
	if m.Screen() != ScreenAgents || len(*asked) != 1 || (*asked)[0] != "acme" {
		t.Fatalf("↵ on the Agents row opens %v and asks for %v:\n%s", m.Screen(), *asked, m.View())
	}
	m = treeModel(acmeRoster())
	f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
	uitest.Golden(t, "agents-80", f)
	has(t, f, "acme › Agents", "› ├─ tester", "running · needs you, 12 min: asks which port to use",
		"├─ web-lead ", "│  ├─ web-builder-1", "queued · waits for web-lead", "off · a note wakes it",
		"down · last active 8 min ago", "off · you stopped it", "└─ ops-builder-2      unread", "$ skein agent")
	if f = uitest.Run(uitest.ModelScreen(m), 80, 24, "esc").Frame; m.Screen() != ScreenFleet {
		t.Errorf("esc opens %v, not the overview:\n%s", m.Screen(), f)
	}
}

// ↵ on any agent of the tree opens its own screen, one that runs and one that
// doesn't, and esc comes back to it in the tree. One that doesn't run goes on
// from there to its start, and esc there comes back to its screen. An app that
// reads no agent offers no key.
//
// What it costs when this fails: a person picks an agent in the tree and lands
// on another one, or loses their place.
func TestPickingAnAgentOfTheTreeOpensItsScreen(t *testing.T) {
	t.Parallel()
	m := treeModel(acmeRoster())
	if f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame; m.Screen() != ScreenAgents || strings.Contains(f, "↵") {
		t.Errorf("with no agent read ↵ opens %v:\n%s", m.Screen(), f)
	}
	m = treeModel(acmeRoster()).Opening(&oneAgent{})
	s := uitest.ModelScreen(m)
	has(t, uitest.Run(s, 80, 24).Frame, "↵  open")
	pressed(m)
	if m.Screen() != ScreenAgent || m.one.name != "tester" {
		t.Fatalf("↵ on tester, which runs, opens %v on %q", m.Screen(), m.one.name)
	}
	uitest.Run(s, 80, 24, "esc", "down", "down", "down")
	on, _ := m.onAgent()
	has(t, m.View(), "↵  open")
	pressed(m)
	m.seeAgent(AgentRead{Fleet: "acme", Name: "web-builder-1", Read: true, Status: StatusQueued})
	if on.Name != "web-builder-1" || m.Screen() != ScreenAgent {
		t.Fatalf("↵ on %q, which is queued, opens %v", on.Name, m.Screen())
	}
	has(t, m.View(), "▌› Start it …", "↵  start …", "$ skein agent start web-builder-1")
	pressed(m)
	m.seeRoster(acmeRoster())
	if m.Screen() != ScreenStart || m.Picked() != on.Name {
		t.Fatalf("↵ on its start opens %v on %q", m.Screen(), m.Picked())
	}
	uitest.Run(s, 80, 24, "esc")
	if m.Screen() != ScreenAgent || m.one.name != on.Name {
		t.Errorf("esc on its start opens %v on %q", m.Screen(), m.one.name)
	}
	uitest.Run(s, 80, 24, "esc")
	if back, _ := m.onAgent(); m.Screen() != ScreenAgents || back.Name != on.Name {
		t.Errorf("esc on its screen opens %v on %q", m.Screen(), back.Name)
	}
	pressed(m)
	m.seeAgent(AgentRead{Fleet: "acme", Name: "web-builder-1", Read: true, Status: StatusQueued})
	pressed(m) // its start, whose reading says it runs by now
	runs := acmeRoster()
	for i := range runs.Members {
		runs.Members[i].Status = StatusRunning
	}
	m.seeRoster(runs)
	has(t, m.View(), "web-builder-1 is running.")
}

// A tree too long for the terminal folds teams, each into its lead's row,
// which counts them, a quiet team before one with an agent down or needing
// you. → shows a folded team and ← folds it, or goes to the lead.
//
// What it costs when this fails: agents drop off the end of the screen and
// nobody knows they are there, or the one that went down is what was hidden.
func TestATreeTooLongFoldsATeamIntoOneCountedRow(t *testing.T) {
	t.Parallel()
	m := treeModel(acmeRoster())
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 17).Frame
	has(t, f, "off · 3 in its team: 1 queued, 2 off", "api-fixer-2")
	if strings.Contains(f, "web-builder-1") || strings.Contains(f, "more") {
		t.Errorf("web-lead's team is not one row:\n%s", f)
	}
	f = uitest.Run(s, 80, 17, "down", "down", "right").Frame
	// at 80 the end may be cut, and says so: the total and who needs you come first
	has(t, f, "› ├─ web-lead", "web-builder-1", "off · 3 in its team (1 needs you): 1 down, 1 queued", "…", "←")
	has(t, uitest.Run(s, 100, 17).Frame, "off · 3 in its team (1 needs you): 1 down, 1 queued, 1 off")
	f = uitest.Run(s, 80, 17, "down", "left", "left").Frame
	if b, _ := m.onAgent(); b.Name != "web-lead" || !b.folded {
		t.Errorf("← on a member, then its lead, is on %q, folded %v:\n%s", b.Name, b.folded, f)
	}
}

// Where nothing is left to fold, the rows above and below the selected one are
// counted: every agent is on a row or in a count.
//
// What it costs when this fails: a fleet of forty agents under no lead shows
// the first screenful as if it were all.
func TestATreeThatCannotFoldCountsWhatIsOutOfView(t *testing.T) {
	t.Parallel()
	flat := Roster{Fleet: "acme", Read: true}
	for i := range 40 {
		flat.Members = append(flat.Members, Member{Name: fmt.Sprintf("agent-%02d", i+1), Status: StatusOff})
	}
	m := treeModel(flat)
	s := uitest.ModelScreen(m)
	for step := range 40 {
		f := uitest.Run(s, 80, 24).Frame
		up, down := 0, 0
		for l := range strings.SplitSeq(f, "\n") {
			if _, rest, ok := strings.Cut(l, "↑ "); ok {
				_, _ = fmt.Sscanf(rest, "%d more", &up)
			}
			if _, rest, ok := strings.Cut(l, "↓ "); ok {
				_, _ = fmt.Sscanf(rest, "%d more", &down)
			}
		}
		if n := strings.Count(f, "agent-") + up + down; n != 40 || !strings.Contains(f, fmt.Sprintf("› agent-%02d", step+1)) {
			t.Fatalf("on agent %d the screen accounts for %d of 40:\n%s", step+1, n, f)
		}
		uitest.Run(s, 80, 24, "down")
	}
}

// Every agent has one row, whatever its lead says: one in no roster, or two
// that lead each other. An unread fleet says why, and lists none.
//
// What it costs when this fails: an agent whose lead was renamed vanishes from
// the tree, or a ring of leads hangs the app.
func TestTheTreeLeavesNoAgentOut(t *testing.T) {
	t.Parallel()
	r := Roster{Read: true, Members: []Member{{Name: "a", Lead: "gone"}, {Name: "b", Lead: "c"}, {Name: "c", Lead: "b"}, {Name: "d", Lead: "d"}}}
	done := make(chan []branch, 1)
	go func() { done <- r.tree(nil) }()
	select {
	case tree := <-done:
		var got []string
		for _, b := range tree {
			got = append(got, b.lines+b.Name)
		}
		if s := strings.Join(got, ","); s != "a,b,└─ c,d" {
			t.Errorf("the tree is %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a ring of leads never ends")
	}
	f := uitest.Run(uitest.ModelScreen(treeModel(Roster{Fleet: "acme", Why: "the disk said no"})), 80, 24).Frame
	has(t, f, "unread", "Couldn't read acme's agents: the disk said no")
}

// A team a person opened stays in view: a tree still too long folds another,
// never a lead above it.
//
// What it costs when this fails: → on a team hides it with its lead's, and the
// selection jumps to a row the person did not choose.
func TestATeamAPersonOpenedIsNotFoldedAwayWithItsLeads(t *testing.T) {
	t.Parallel()
	r := Roster{Fleet: "acme", Read: true, Members: []Member{{Name: "hub"}, {Name: "web-lead", Lead: "hub"}, {Name: "web-builder-1", Lead: "web-lead"}}}
	for i := range 12 {
		r.Members = append(r.Members, Member{Name: fmt.Sprintf("helper-%02d", i+1), Lead: "web-builder-1"})
	}
	m := treeModel(r)
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 17, "down", "down")
	if b, _ := m.onAgent(); b.Name != "web-builder-1" || !b.folded {
		t.Fatalf("the tree opens with %q selected, folded %v", b.Name, b.folded)
	}
	f := uitest.Run(s, 80, 17, "right").Frame
	if b, _ := m.onAgent(); b.Name != "web-builder-1" || b.folded {
		t.Errorf("→ on web-builder-1 is on %q, folded %v:\n%s", b.Name, b.folded, f)
	}
	has(t, f, "helper-01", "more")
}

// The tree opens on the agent that has needed you longest, past a need that
// names none of the fleet's agents.
//
// What it costs when this fails: the tree opens on the top agent, and the one
// that waits for a person is not where they look.
func TestTheTreeOpensOnTheFirstNeedOfAnAgent(t *testing.T) {
	t.Parallel()
	m := treeModel(acmeRoster())
	m.world.Needs = append([]Need{{Fleet: "acme", Agent: "The nightly check", Reason: "failed", Since: at(-30)}}, m.world.Needs...)
	uitest.Run(uitest.ModelScreen(m), 80, 24)
	if b, _ := m.onAgent(); b.Name != "tester" {
		t.Errorf("the tree opens on %q, not tester", b.Name)
	}
}

// The tree and the counts over it are of one reading: it opens on the agents the
// counts were read with, before its own reading ends, one that ends later moves no agent
// away from them, and the next counts move both.
//
// What it costs when this fails: for eight seconds after a stop the title says
// that three run and the tree shows four, and a person can't tell which is so.
func TestTheTreeAndItsCountsAreOfOneReading(t *testing.T) {
	t.Parallel()
	world := func(hub, web Status, running int) World {
		w := fourFleets()
		for i := range w.Fleets {
			if f := &w.Fleets[i]; f.Name == "acme" {
				f.Read, f.Agents, f.Running, f.Off = true, 2, running, 2-running
				f.Members = []Member{{Name: "hub", Status: hub}, {Name: "web", Lead: "hub", Status: web}}
			}
		}
		return w
	}
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(world(StatusRunning, StatusRunning, 2))
	m.width, m.height = 80, 24
	m.openAgents("acme")
	has(t, inLine(m.View()), "2 running", "hub running └─ web running")
	m.Update(rosterMsg{roster: Roster{Fleet: "acme", Read: true, Members: []Member{{Name: "hub", Status: StatusRunning}, {Name: "web", Lead: "hub", Status: StatusOff}}}})
	has(t, inLine(m.View()), "2 running", "hub running └─ web running")
	m.Showing(world(StatusRunning, StatusOff, 1))
	has(t, inLine(m.View()), "1 running", "hub running └─ web off")
}
