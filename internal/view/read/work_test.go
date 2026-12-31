package read

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/projectscope"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A shell or monitor launched before a resume went with the process it ran
// under, though the transcript the resumed session goes on writing left it
// open: it is unknown, and the panel's counts and the fleet's line
// leave it out.
//
// What it costs when this fails: an agent resumed after a night reads
// "+21" and the fleet "29 shells running", all of them gone.
func TestWorkFromTheProcessBeforeAResumeIsNotRunning(t *testing.T) {
	now := time.Date(2026, 10, 22, 16, 0, 0, 0, time.UTC)
	resumed := now.Add(-time.Hour)
	p := &project{w: &world{now: now, table: proc.Table{
		7: {PID: 7, PPID: 1, Name: "claude"},
		8: {PID: 8, PPID: 7, Name: "zsh", Start: lstart(resumed.Add(time.Minute + time.Second))},
		9: {PID: 9, PPID: 7, Name: "zsh", Start: lstart(resumed.Add(-time.Minute))},
	}}}
	ag := &agent{alive: spec.Yes, rec: &spec.SessionRead{Record: spec.Session{PID: 7, StartedAt: resumed.UnixMilli()}},
		current: &transcript.File{Background: []transcript.Background{
			{Kind: transcript.KindMonitor, What: "wait for the push", Start: resumed.Add(-2 * time.Hour), Status: "launched"},
			{Kind: transcript.KindShell, What: "make check", Start: resumed.Add(-time.Minute), Status: "launched"},
			{Kind: transcript.KindMonitor, What: "watch the run", Start: resumed.Add(time.Minute), Status: "launched"},
		}}}
	n, out := p.work(ag, string(contract.Idle))
	if n.Shells != 0 || n.Monitors != 1 {
		t.Errorf("running: %d shells, %d monitors; want 0 and 1", n.Shells, n.Monitors)
	}
	for _, w := range out {
		want := string(contract.Unknown)
		if w.What == "watch the run" {
			want = "launched"
		}
		if w.Status != want {
			t.Errorf("%q is %s, not %s", w.What, w.Status, want)
		}
	}
}

func lstart(t time.Time) string { return t.UTC().Format("Mon Jan _2 15:04:05 2006") }

// A shell or monitor launched since the resume runs only while a live
// shell of the agent's tree stands behind it: one that started at its
// launch, or, where the table's starts are not times, one of as many as
// there are. A foreground subagent runs only while the agent works.
//
// What it costs when this fails: an agent with one zsh left reads ">_ 8 ·
// 1 sub", and a monitor long gone reads "running · 1.1 h · 0 MB · 0% CPU".
func TestWorkRunsOnlyWithALiveShellBehindIt(t *testing.T) {
	now := time.Date(2026, 10, 22, 16, 0, 0, 0, time.UTC)
	began := now.Add(-2 * time.Hour)
	bg := []transcript.Background{
		{Kind: transcript.KindShell, What: "go test ./...", Start: now.Add(-10 * time.Minute), Status: "launched"},
		{Kind: transcript.KindMonitor, What: "push99", Start: now.Add(-66 * time.Minute), Status: "launched"},
		{Kind: transcript.KindShell, What: "make check", Start: now.Add(-30 * time.Minute), Status: "launched"},
		{Kind: transcript.KindSubagent, What: "Explore: find it", Start: now.Add(-5 * time.Minute), Status: "running"},
	}
	tree := func(starts ...string) proc.Table {
		t := proc.Table{7: {PID: 7, PPID: 1, Name: "claude"}, 20: {PID: 20, PPID: 7, Name: "caffeinate"}}
		for i, s := range starts {
			t[30+i] = proc.Proc{PID: 30 + i, PPID: 7, Name: "zsh", Start: s}
		}
		return t
	}
	for _, c := range []struct {
		name  string
		table proc.Table
		state contract.State
		want  [2]int // shells and monitors running
		subs  int
	}{
		{"one zsh, at the test's launch", tree(lstart(now.Add(-10*time.Minute + time.Second))), contract.Idle, [2]int{1, 0}, 0},
		{"no zsh at all", tree(), contract.Working, [2]int{0, 0}, 1},
		{"a zsh at no launch", tree(lstart(now.Add(-50 * time.Minute))), contract.Idle, [2]int{0, 0}, 0},
		{"two zsh whose starts are ticks", tree("1234", "5678"), contract.Idle, [2]int{2, 0}, 0},
	} {
		p := &project{w: &world{now: now, table: c.table, r: &Reader{cfg: Config{ProcStart: proc.When}}}}
		ag := &agent{alive: spec.Yes, rec: &spec.SessionRead{Record: spec.Session{PID: 7, StartedAt: began.UnixMilli()}},
			current: &transcript.File{Background: bg}}
		n, _ := p.work(ag, string(c.state))
		if n.Shells != c.want[0] || n.Monitors != c.want[1] || n.Subagents != c.subs {
			t.Errorf("%s: %d shells, %d monitors, %d subagents; want %v and %d", c.name, n.Shells, n.Monitors, n.Subagents, c.want, c.subs)
		}
	}
}

// A background subagent with no end runs only while its agent works and
// its own transcript still grows: one launched two hours ago whose last
// line is as old is not running, whatever its launch said.
//
// What it costs when this fails: the fleet reads "2 subagents running" for
// two that finished hours ago, and an idle bird carries "1 sub".
func TestABackgroundSubagentRunsOnlyWhileItsTranscriptGrows(t *testing.T) {
	now := time.Date(2026, 10, 22, 18, 0, 0, 0, time.UTC)
	began := now.Add(-3 * time.Hour)
	bg := []transcript.Background{{Kind: transcript.KindSubagent, ID: "a1", What: "Explore: find it",
		Start: now.Add(-2 * time.Hour), Status: "launched", Async: true}}
	for _, c := range []struct {
		name  string
		state contract.State
		last  time.Time
		file  string
		subs  int
	}{
		{"working, a line a minute ago", contract.Working, now.Add(-time.Minute), "agent-a1.jsonl", 1},
		{"working, its last line two hours ago", contract.Working, now.Add(-2 * time.Hour), "agent-a1.jsonl", 0},
		{"idle, a line a minute ago", contract.Idle, now.Add(-time.Minute), "agent-a1.jsonl", 0},
		{"working, no transcript of its own", contract.Working, now.Add(-time.Minute), "agent-b2.jsonl", 0},
	} {
		p := &project{w: &world{now: now, table: proc.Table{7: {PID: 7, PPID: 1, Name: "claude"}}}}
		ag := &agent{alive: spec.Yes, rec: &spec.SessionRead{Record: spec.Session{PID: 7, StartedAt: began.UnixMilli()}},
			current: &transcript.File{Background: bg},
			subs:    []*transcript.File{{Path: "/x/s/subagents/" + c.file, Last: c.last}}}
		n, out := p.work(ag, string(c.state))
		if n.Subagents != c.subs {
			t.Errorf("%s: %d subagents running; want %d", c.name, n.Subagents, c.subs)
		}
		if c.subs == 0 && out[0].Status != string(contract.Unknown) {
			t.Errorf("%s: it is %s, not unknown", c.name, out[0].Status)
		}
	}
}

// An earlier session of a declared agent, which Claude tells apart by a
// ref, is that agent, not a session outside the fleet: the hub's message to
// "e2e [8f61ba]" stays in the fleet, whoever else declares e2e, and the
// message says it was inferred. A ref'd name this project does not declare
// is unresolved, and outside asks whose it is in plain words.
//
// What it costs when this fails: OUTSIDE lists the fleet's own e2e, and the
// feed says the hub's message left the fleet.
func TestASessionsRefNamesTheAgentItIsNamedFor(t *testing.T) {
	acme := &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "hub"}, {Name: "e2e"}}}
	p := &project{f: acme, w: &world{}, byName: map[string]*agent{"hub": {}, "e2e": {}}, bySession: map[string]string{}}
	for in, want := range map[string]string{
		"e2e":               "e2e",
		"e2e [8f61ba]":      "e2e",
		"e2e [not-ref]":     "",
		"e2e [8f]":          "",
		"stranger [8f61ba]": "",
		"e2e[8f61ba]":       "",
	} {
		if got := p.roster(in); got != want {
			t.Errorf("roster(%q) = %q, want %q", in, got, want)
		}
	}
	if !p.inferred("e2e [8f61ba]") || p.inferred("e2e") {
		t.Error("only the ref'd name is inferred")
	}
	shop := &formation.Formation{Project: "shop", Agents: []formation.Agent{{Name: "e2e"}, {Name: "scout"}}}
	mill := &formation.Formation{Project: "mill", Agents: []formation.Agent{{Name: "scout"}}}
	p.w.projects = []projectscope.Project{{Name: "shop", Status: projectscope.OK, Formation: shop}, {Name: "mill", Status: projectscope.OK, Formation: mill}}
	if got := p.roster("e2e [8f61ba]"); got != "e2e" {
		t.Errorf("with shop declaring e2e too, acme's own reads %q", got)
	}
	// a name acme does not declare: outside asks whose it is, never "not in roster"
	if o := p.resolveOutside("scout [8f61ba]"); o.Label != "scout: shop's or mill's?" {
		t.Errorf("outside: %+v", o)
	}
}

// A session outside the fleet that a live record speaks for shows what the
// record says: its state, a description of what it is and its folder, with
// the person's home written ~. One no record speaks for stays unknown with no
// folder, never a guess (#182).
//
// What it costs when this fails: every OUTSIDE entry reads unknown, with
// nothing to say what it is doing or where.
func TestAnOutsideSessionShowsWhatTheListSaysOfIt(t *testing.T) {
	acme := &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "hub"}}}
	tidy := &formation.Formation{Project: "tidy", Agents: []formation.Agent{{Name: "reviewer"}}}
	rec := func(pid int, name, status, cwd string) spec.SessionRead {
		return spec.SessionRead{Record: spec.Session{PID: pid, Name: name, Status: status, Cwd: cwd}, Source: spec.SourceList}
	}
	p := &project{f: acme, w: &world{
		r:        &Reader{cfg: Config{ClaudeHome: filepath.FromSlash("/box/you/.claude"), Observe: observe.Port{}}},
		table:    proc.Table{7: {PID: 7, PPID: 1, Name: "claude"}, 8: {PID: 8, PPID: 1, Name: "claude"}},
		projects: []projectscope.Project{{Name: "tidy", Status: projectscope.OK, Formation: tidy}},
		records: []spec.SessionRead{
			rec(7, "reviewer", spec.StatusIdle, filepath.FromSlash("/box/you/repos/tidy")), // as the system writes a folder
			rec(8, "scratch", spec.StatusBusy, "/box/other"),
			rec(9, "gone", spec.StatusIdle, "/box/you/gone"), // not in the table: not alive
		},
	}}
	o := p.resolveOutside("reviewer")
	if o.State != string(contract.Idle) || o.Description != "an agent of tidy" || o.Dir == nil || *o.Dir != "~/repos/tidy" {
		t.Errorf("a declared agent of another project: %+v", o)
	}
	o = p.resolveOutside("scratch")
	if o.State != string(contract.Working) || o.Description != "a session in no roster" || o.Dir == nil || *o.Dir != "/box/other" {
		t.Errorf("a session in no roster: %+v", o)
	}
	o = p.resolveOutside("gone")
	if o.State != string(contract.Unknown) || o.Dir != nil {
		t.Errorf("a session no live record speaks for: %+v", o)
	}
}

// Every session outside the fleet that the project talked to is one entry:
// a session in no roster, whose label is its own name, as well as another
// project's agent, and two refs of one name once.
//
// What it costs when this fails: OUTSIDE leaves out every session in no
// roster, and the page never shows the one most likely to need a look.
func TestEverySessionOutsideTheFleetIsOneEntry(t *testing.T) {
	acme := &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "hub"}}}
	tidy := &formation.Formation{Project: "tidy", Agents: []formation.Agent{{Name: "reviewer"}, {Name: "scout"}}}
	kit := &formation.Formation{Project: "kit", Agents: []formation.Agent{{Name: "scout"}}}
	at := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	from := func(name string, minute int) message {
		return message{at: at.Add(time.Duration(minute) * time.Minute), from: name, fromOut: true, to: "hub"}
	}
	p := &project{f: acme, w: &world{r: &Reader{cfg: Config{Observe: observe.Port{}}}, projects: []projectscope.Project{
		{Name: "tidy", Status: projectscope.OK, Formation: tidy}, {Name: "kit", Status: projectscope.OK, Formation: kit},
	}}, msgs: []message{
		from("scratch", 1), from("scratch", 2), from("reviewer", 3), from("scout [8f61ba]", 4), from("scout [9a72cb]", 5),
		{at: at.Add(6 * time.Minute), from: "hub", to: "gone", toOut: true},
	}}
	var got []string
	for _, o := range p.outside(at, at.Add(time.Hour)) {
		got = append(got, o.Label)
	}
	want := []string{"gone", "scout: tidy's or kit's?", "scratch", "tidy · reviewer"}
	if !slices.Equal(got, want) {
		t.Errorf("outside: %q, want %q", got, want)
	}
}

// An outside session that runs in a Superset terminal shows the terminal's
// title with what it is; one Superset can't be asked about, or has no
// terminal for, shows the description alone (#306).
//
// What it costs when this fails: OUTSIDE says nothing of where a session
// runs, or the view fails on a Superset that is not there.
func TestAnOutsideSessionShowsItsSupersetTerminalTitle(t *testing.T) {
	acme := &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "hub"}}}
	for _, c := range []struct {
		name   string
		titles func(context.Context) (map[string]string, error)
		want   string
	}{
		{"a terminal", func(context.Context) (map[string]string, error) {
			return map[string]string{"scratch": "◑ scratch"}, nil
		}, `a session in no roster (Superset terminal "◑ scratch")`},
		{"none for it", func(context.Context) (map[string]string, error) {
			return map[string]string{"other": "other"}, nil
		}, "a session in no roster"},
		{"unread", func(context.Context) (map[string]string, error) { return nil, errors.New("no superset") }, "a session in no roster"},
		{"not configured", nil, "a session in no roster"},
	} {
		p := &project{f: acme, w: &world{r: &Reader{cfg: Config{Terminals: c.titles, Observe: observe.Port{}}}}}
		if o := p.resolveOutside("scratch"); o.Description != c.want {
			t.Errorf("%s: %q, want %q", c.name, o.Description, c.want)
		}
	}
}
