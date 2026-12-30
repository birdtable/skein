package cmd

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// teamed is acme with a team of three under a lead of its own, and room for
// four agents.
const teamed = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 4

[teams.core]
lead  = "lead-a"
share = 1.0

[agents]
hub    = { kind = "lead", repo = "me/acme" }
a1     = { kind = "builder", team = "core", reports_to = "lead-a", repo = "me/acme" }
a2     = { kind = "builder", team = "core", reports_to = "lead-a", repo = "me/acme" }
lead-a = { kind = "lead", team = "core", reports_to = "hub", repo = "me/acme" }
d1     = { kind = "builder", reports_to = "hub", repo = "me/acme" }
`

// ownLines are the lines of a run that name this machine's folders: the
// warnings over them and the files a first start writes.
var ownLines = regexp.MustCompile(`(?m)^ *(warning: |(would )?(write|register) ).*\n`)

// newTeamed is teamed's project with each agent's worktree made, and hub and
// d1 running at work.
func newTeamed(t *testing.T) *project {
	t.Helper()
	p := newProject(t, teamed)
	for _, a := range []string{"hub", "lead-a", "a1", "a2", "d1"} {
		p.worktree(t, a)
	}
	p.fake.Hold("acme", "hub")
	p.fake.Hold("acme", "d1")
	p.session(t, map[string]string{"hub": "busy", "d1": "busy"})
	return p
}

// runTold runs do with no outcome told yet, and answers its lines without this
// machine's own, its exit, and what it told of each agent.
func runTold(t *testing.T, do func() int) (string, int, map[string]string) {
	t.Helper()
	was := ui.SwapOutcomes(nil)
	defer ui.SwapOutcomes(was)
	out, code := capture(t, do)
	of := map[string]string{}
	for _, o := range ui.Outcomes() {
		of[o.Name] = o.Result
	}
	return ownLines.ReplaceAllString(out, ""), code, of
}

// A dry run of one start says every check's reading, in the order a start asks
// them (R4), and starts nothing.
//
// What it costs when this fails: a person can't see which check holds a start,
// or how near the others are, without starting the agent.
func TestADryStartSaysEachChecksReading(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := newTeamed(t)
	dryRun(t, true)
	out, code, _ := runTold(t, func() int { return Start(StartOptions{File: p.file, Name: "a1"}) })
	if code != 0 || len(p.starts()) != 0 {
		t.Fatalf("exit %d, starts %v\n%s", code, p.starts(), out)
	}
	at := -1
	for _, g := range []string{"cap", "share", "kind", "phase", "machine", "memory", "disk", "account", "holder", "setup"} {
		i := strings.Index(out, "\n  "+g+" ")
		if i <= at {
			t.Errorf("%s is missing or out of R4's order:\n%s", g, out)
		}
		at = i
	}
	golden(t, "screen-start-readings.txt", out)
}

// A start of a team is one plan in a dry run and a start each in a real one,
// its lead first; the agent there is no room for waits, and holds back no
// other. Names on one line go the same way.
//
// What it costs when this fails: a dry run promises starts the cap refuses, or
// one agent that must wait keeps the rest of its team down.
func TestSeveralAgentsStartTheLeadFirst(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := newTeamed(t)
	dryRun(t, true)
	out, code, of := runTold(t, func() int { return Start(StartOptions{File: p.file, Team: "core"}) })
	if code != 0 || len(p.starts()) != 0 || of["lead-a"] != ui.ResultPlanned || of["a1"] != ui.ResultPlanned || of["a2"] != ui.ResultQueued {
		t.Fatalf("dry run: exit %d, starts %v, told %v\n%s", code, p.starts(), of, out)
	}
	golden(t, "screen-start-team-dry.txt", out)

	dryRun(t, false)
	out, code, of = runTold(t, func() int { return Start(StartOptions{File: p.file, Names: []string{"a2", "d1", "lead-a", "a1"}}) })
	if code != 0 || !slices.Equal(p.starts(), []string{"lead-a", "a1"}) {
		t.Fatalf("exit %d, starts %v\n%s", code, p.starts(), out)
	}
	if of["d1"] != ui.ResultStarted || of["a1"] != ui.ResultStarted || of["a2"] != ui.ResultQueued || !strings.Contains(out, "4 agents: 3 running, 1 queued") {
		t.Fatalf("told %v\n%s", of, out)
	}
	golden(t, "screen-start-several.txt", out)
}

// A pause of a team closes its idle agents, leaves first, and says why each
// other is left running; the exit is a refusal's.
//
// What it costs when this fails: one agent at work keeps its idle teammates
// open, or its refusal is lost and the team reads as paused.
func TestATeamsPauseLeavesTheOnesAtWork(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := newTeamed(t)
	dryRun(t, false)
	out, code, _ := runTold(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Team: "core"}) })
	if code != 0 || p.closes() != 0 || !strings.Contains(out, "no agent of team core is running") {
		t.Fatalf("a team that is down: exit %d, closes %d\n%s", code, p.closes(), out)
	}
	for _, a := range []string{"a1", "a2", "lead-a"} {
		p.fake.Hold("acme", a)
	}
	p.session(t, map[string]string{"hub": "busy", "d1": "busy", "a1": "idle", "a2": "busy", "lead-a": "idle"})
	pause := func() int { return Park(t.Context(), ParkOptions{File: p.file, Team: "core"}) }
	dryRun(t, true)
	out, code, of := runTold(t, pause)
	if code != ending.Code(ending.Refused) || p.closes() != 0 || of["a1"] != ui.ResultPlanned || of["a2"] != ui.ResultRefused {
		t.Fatalf("dry run: exit %d, closes %d, told %v\n%s", code, p.closes(), of, out)
	}
	golden(t, "screen-pause-team-dry.txt", out)

	dryRun(t, false)
	p.fake.Fail["close"] = errors.New("pane is busy") // spent on the first close, a1's
	out, code, of = runTold(t, pause)
	if code == 0 || of["a1"] == ui.ResultParked || of["a2"] != ui.ResultRefused || of["lead-a"] != ui.ResultParked {
		t.Fatalf("exit %d, closes %d, told %v\n%s", code, p.closes(), of, out)
	}
}

// Several agents are refused whole, as wrong usage, before one is touched: a
// name and a team, a name twice, a name or a team the roster does not declare.
//
// What it costs when this fails: a mistyped last name is found after the first
// agents were started or closed.
func TestSeveralAgentsAreCheckedBeforeOneIsTouched(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := newTeamed(t)
	dryRun(t, false)
	for _, c := range []struct {
		names      []string
		team, says string
	}{
		{[]string{"a1", "a2"}, "core", "takes agents' names or --team, not both"},
		{[]string{"a1", "a1"}, "", "a1 is named twice"},
		{[]string{"a1", "zed"}, "", "zed"},
		{nil, "zed", "acme has no team called zed"},
	} {
		for verb, do := range map[string]func() int{
			"start": func() int { return Start(StartOptions{File: p.file, Names: c.names, Team: c.team}) },
			"pause": func() int { return Park(t.Context(), ParkOptions{File: p.file, Names: c.names, Team: c.team}) },
		} {
			out, code, of := runTold(t, do)
			if code != ending.Code(ending.Usage) || !strings.Contains(out, c.says) || len(of) != 0 || len(p.starts()) != 0 || p.closes() != 0 {
				t.Errorf("%s %v --team %q: exit %d, told %v\n%s", verb, c.names, c.team, code, of, out)
			}
		}
	}
}
