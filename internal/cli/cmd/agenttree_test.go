package cmd

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// treeReport is a fleet of three teams under a hub of none: core, the largest,
// whose builder leads an agent of data; data, one of whom needs a person; and
// ops, one agent, which no row could make shorter.
func treeReport() StatusReport {
	at := func(name, lead, team string, state contract.State) AgentStatus {
		return AgentStatus{Name: name, Role: "builder", ReportsTo: lead, Team: team, State: string(state)}
	}
	r := StatusReport{Project: "acme", Agents: []AgentStatus{
		at("hub", "operator", "", contract.Working),
		at("core-lead", "hub", "core", contract.Working),
		at("core-1", "core-lead", "core", contract.Idle),
		at("core-2", "core-lead", "core", contract.Idle),
		at("core-3", "core-lead", "core", contract.Idle),
		at("data-lead", "hub", "data", contract.Idle),
		at("data-1", "data-lead", "data", contract.WaitingOnYou),
		at("data-2", "core-1", "data", contract.Idle),
		at("ops-1", "hub", "ops", contract.Idle),
	}}
	r.Agents[6].Needs = "an answer"
	return r
}

// drawn is r's tree at a terminal height lines high, 0 where it is unknown.
func drawn(t *testing.T, r StatusReport, height int) []string {
	t.Helper()
	useConsole(t, NewConsole(ui.On(ui.Terminal{Width: 120, Height: height})))
	out, _ := capture(t, func() int { printTree(r, 0); return 0 })
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

// A tree the terminal holds is drawn whole, and so is one printed where there
// is no height to fit. A taller one folds a team into one row that counts its
// agents by state and names the line that shows them: the largest first, one
// somebody is needed in last, a team of one never. No agent is left out: each
// has its row, or is counted in its team's.
//
// What it costs when this fails: the top of a large fleet scrolls away, or an
// agent is missing from the tree and nothing says so.
func TestATallTreeFoldsItsTeamsAndCutsNobody(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's console
	r := treeReport()
	row := func(lines []string, name string) string {
		i := slices.IndexFunc(lines, func(l string) bool {
			return strings.HasPrefix(strings.TrimLeft(l, "|`- "), name+" ")
		})
		if i < 0 {
			return ""
		}
		return lines[i]
	}
	for name, c := range map[string]struct {
		height, lines int
		folded        []string
	}{
		"no terminal":        {0, 10, nil},
		"it fits":            {12, 10, nil},
		"one line too many":  {11, 7, []string{"core"}},
		"no room for either": {6, 5, []string{"core", "data"}},
		"no room at all":     {3, 5, []string{"core", "data"}},
	} {
		lines := drawn(t, r, c.height)
		if len(lines) != c.lines || lines[0] != "operator" {
			t.Errorf("%s: %d lines, want %d under the operator:\n%s", name, len(lines), c.lines, strings.Join(lines, "\n"))
		}
		for _, a := range r.Agents {
			if in := slices.Contains(c.folded, a.Team); in == (row(lines, a.Name) != "") {
				t.Errorf("%s: %s has a row: %v, want %v:\n%s", name, a.Name, in, !in, strings.Join(lines, "\n"))
			}
		}
		for _, team := range c.folded {
			want := map[string][]string{
				"core": {"4 agents", "1 working, 3 idle", "skein agent --team core"},
				"data": {"3 agents", "2 idle", "1 waiting on you", "1 needs you", "skein agent --team data"},
			}[team]
			says(t, name+": "+team+"'s row", row(lines, team), want...)
		}
	}
	if lines := drawn(t, r, 11); !strings.HasPrefix(row(lines, "data-2"), "   |  `- ") {
		t.Errorf("an agent whose lead is folded is not under its lead's row:\n%s", strings.Join(lines, "\n"))
	}
}

// A tree that just fits is drawn whole with everything the command prints
// above and below it still on the screen, beside the line typed and the prompt.
// One line less folds a team, and then all of it is on the screen again.
//
// What it costs when this fails: the count line, the first thing a person
// reads, scrolls off the top of a fleet that nearly fills the terminal.
func TestATreeThatJustFitsLeavesTheLinesAroundItOnTheScreen(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's console
	for name, c := range map[string]struct {
		above int
		line  []string
		last  string
	}{
		"nothing beside it":            {},
		"a count line":                 {above: 2},
		"a count line and its picker":  {above: 3},
		"a line first, and lines last": {above: 2, line: []string{"the Engine rests"}, last: "12:00: the safety round"},
	} {
		r := treeReport()
		r.LastRound = c.last
		said := func(height int) (rows int, out string) {
			useConsole(t, NewConsole(ui.On(ui.Terminal{Width: 120, Height: height})))
			out, _ = capture(t, func() int {
				return sayStatus(envDirs(t), r, StatusOptions{Tree: true, Above: c.above}, c.line, true)
			})
			return c.above + strings.Count(out, "\n"), out
		}
		whole, _ := said(0)
		fits := whole + typedRows
		if rows, out := said(fits); rows != whole || strings.Contains(out, "--team") {
			t.Errorf("%s: %d rows in a terminal of %d, want all %d and no team folded:\n%s", name, rows, fits, whole, out)
		}
		if rows, out := said(fits - 1); rows+typedRows > fits-1 || !strings.Contains(out, "skein agent --team core") {
			t.Errorf("%s: %d rows in a terminal of %d, want core folded and every row on the screen:\n%s", name, rows, fits-1, out)
		}
	}
}

// The tree's row says the one fact that matters of an agent beside its state:
// what holds its start, what the runtime notes, since when it is down, and its
// context only where nothing else is to say. What it needs of a person is
// always said.
//
// What it costs when this fails: a person reads a context of 40,000 beside a
// queued agent and has to look up what it waits for.
func TestATreesRowSaysTheFactThatMatters(t *testing.T) { //nolint:paralleltest // serial: it swaps the clock and the package's console
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	swap(t, &fleetNow, func() time.Time { return now })
	used := 40000
	down := func(state contract.State, ago time.Duration) AgentStatus {
		return AgentStatus{State: string(state), Engine: &EngineAgent{State: spec.AgentStopped, Since: now.Add(-ago)}}
	}
	for name, c := range map[string]struct {
		a         AgentStatus
		want, not string
	}{
		"queued":          {AgentStatus{State: string(contract.Queued), Why: "queued: behind hub", Context: &used}, "behind hub", "held by"},
		"a note":          {AgentStatus{State: string(contract.Idle), Note: "paused for room", Context: &used}, "paused for room", "40,000"},
		"down today":      {down(contract.StoppedUnexpectedly, 2*time.Hour), "down since 10:00", "Dec"},
		"down since long": {down(contract.Exited, 48*time.Hour), "down since 21 Dec 12:00", ""},
		"running":         {AgentStatus{State: string(contract.Idle), Context: &used}, "40,000", "down since"},
		"needed":          {AgentStatus{State: string(contract.WaitingOnYou), Needs: "an answer", Context: &used}, "needs you: an answer", "40,000"},
		"needed, noted":   {AgentStatus{State: string(contract.WaitingOnYou), Note: "permission prompt", Needs: "permission prompt", Context: &used}, "needs you: permission prompt", "permission prompt  needs"},
	} {
		c.a.Name, c.a.Role, c.a.ReportsTo = "builder", "builder", "operator"
		out := strings.Join(drawn(t, StatusReport{Agents: []AgentStatus{c.a}}, 0), "\n")
		if !strings.Contains(out, c.want) || c.not != "" && strings.Contains(out, c.not) {
			t.Errorf("%s: want %q and not %q:\n%s", name, c.want, c.not, out)
		}
	}
}

// teamsRoster is twoAgents' fleet in two teams.
const teamsRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3

[teams.core]
share = 0.5
lead = "hub"

[teams.data]
share = 0.5

[agents]
hub = { kind = "lead", team = "core", repo = "me/acme" }
builder = { kind = "builder", team = "core", reports_to = "hub", repo = "me/acme" }
reader = { kind = "builder", team = "data", reports_to = "hub", repo = "me/acme" }
`

// --team shows one team under whom it answers to, in the tree and in --json;
// a team the roster has not is refused, naming the nearest it has.
//
// What it costs when this fails: a person who asks for one team reads the
// whole fleet, or reads an empty tree for a mistyped name and takes the team
// for gone.
func TestATeamsTreeIsThatTeamAlone(t *testing.T) { //nolint:paralleltest // serial: it reads the package's seams
	p := newProject(t, teamsRoster)
	status := func(o StatusOptions) (string, int) {
		o.File, o.Tree = p.file, true
		return capture(t, func() int { return Status(envDirs(t), o) })
	}
	out, code := status(StatusOptions{Team: "data"})
	if code != 0 || !strings.Contains(out, "hub\n`- reader") || strings.Contains(out, "- builder") {
		t.Errorf("data's tree: exit %d, want reader alone, under hub:\n%s", code, out)
	}
	out, code = status(StatusOptions{Team: "core", JSON: true})
	var r StatusReport
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 0 {
		t.Fatalf("core's --json: exit %d, %v:\n%s", code, err, out)
	}
	if len(r.Agents) != 2 || r.Agents[0].Name != "hub" || r.Agents[1].Name != "builder" || r.Agents[1].ReportsTo != "hub" {
		t.Errorf("core's --json: %+v, want hub, and builder with its lead", r.Agents)
	}
	out, code = status(StatusOptions{Team: "dat"})
	if code != ending.Code(ending.Usage) || !strings.Contains(out, `acme has no team "dat"`) || !strings.Contains(out, "Did you mean data?") {
		t.Errorf("a team it has not: exit %d:\n%s", code, out)
	}
}

// --plain is one line an agent, in the tree's order and with nothing drawn: the
// name, the kind, the lead, the state and what matters, a tab between each.
//
// What it costs when this fails: a script that cuts the lines at their tabs
// reads a drawing for a name, or loses an agent whose line was split.
func TestPlainIsOneLineAnAgent(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's console
	r := treeReport()
	r.Agents[2].Why, r.Agents[2].Note = "its record\nis\tunread", "parked"
	useConsole(t, NewConsole(ui.On(ui.Terminal{})))
	out, code := capture(t, func() int { return printPlain(r, false) })
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	var names []string
	for _, l := range lines {
		cells := strings.Split(l, "\t")
		if len(cells) != 5 {
			t.Fatalf("%q has %d cells, want 5:\n%s", l, len(cells), out)
		}
		names = append(names, cells[0])
	}
	want := []string{"hub", "core-lead", "core-1", "data-2", "core-2", "core-3", "data-lead", "data-1", "ops-1"}
	if code != 0 || !slices.Equal(names, want) {
		t.Errorf("exit %d, agents %q, want %q", code, names, want)
	}
	if lines[2] != "core-1\tbuilder\tcore-lead\tidle\tparked; its record is unread" {
		t.Errorf("core-1's line: %q", lines[2])
	}
	r.NoList = "claude's session list is unread"
	out, code = capture(t, func() int { return printPlain(r, true) })
	if code != ending.Code(ending.Failed) || !strings.HasPrefix(out, "acme\thub\tbuilder\toperator\tworking\t") {
		t.Errorf("of several fleets, the list unread: exit %d, want it failed and each line led by its fleet:\n%s", code, out)
	}
}

// --all-fleets says every fleet skein knows, by name. One that can't be read is
// said in its place, with why, and does not hide the others; the run then ends
// failed.
//
// What it costs when this fails: one moved roster hides every other fleet, or
// is left out and a person takes its agents for stopped.
func TestAllFleetsSaysEachAndTheOneItCouldNotRead(t *testing.T) { //nolint:paralleltest // serial: it reads the package's seams
	p, d := newProject(t, teamsRoster), envDirs(t)
	register := func(name, file string) {
		t.Helper()
		if _, err := registry.Register(d, name, file, time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	status := func(o StatusOptions) (string, int) {
		o.Tree, o.AllFleets = true, true
		return capture(t, func() int { return Status(d, o) })
	}
	if out, _ := status(StatusOptions{}); !strings.Contains(out, "skein knows no fleet yet") {
		t.Errorf("with no fleet:\n%s", out)
	}
	register("acme", p.file)
	if out, code := status(StatusOptions{}); code != 0 || !strings.HasPrefix(out, "acme\n") || !strings.Contains(out, "`- hub") {
		t.Errorf("one fleet: exit %d, want its name and its tree:\n%s", code, out)
	}
	register("aaa-gone", filepath.Join(isolate.TempDir(t), "skein.toml"))
	out, code := status(StatusOptions{})
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "aaa-gone is not read, ") || !strings.Contains(out, "`- hub") {
		t.Errorf("one fleet unread: exit %d, want it said and acme's tree after it:\n%s", code, out)
	}
	out, code = status(StatusOptions{JSON: true})
	var all FleetsReport
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatalf("--json: %v:\n%s", err, out)
	}
	if code != ending.Code(ending.Failed) || len(all.Fleets) != 2 || all.Fleets[0].Project != "aaa-gone" || len(all.Fleets[0].Unread) != 1 ||
		all.Fleets[1].Project != "acme" || len(all.Fleets[1].Agents) != 3 {
		t.Errorf("--json: exit %d, want both fleets, the unread one with why:\n%s", code, out)
	}
}
