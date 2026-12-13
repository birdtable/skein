package acceptance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// stopFlagRows are stop's refusals of its flags, each through the binary with its exit code and
// words (hard rule 12). None needs a roster: stop refuses these before it opens one.
var stopFlagRows = []flagRow{
	{name: "stop NAME --all is one or the other", args: []string{"stop", "builder", "--all"}, flags: []string{"--all"},
		code: ending.Code(ending.Usage), stderr: []string{"stop takes an agent's name, or --all, or --team, and not both"}},
	{name: "stop NAME --team is one or the other", args: []string{"stop", "builder", "--team", "core"}, flags: []string{"--team"},
		code: ending.Code(ending.Usage), stderr: []string{"stop takes an agent's name, or --all, or --team, and not both"}},
	{name: "stop --all --team is one or the other", args: []string{"stop", "--all", "--team", "core"}, flags: []string{"--all", "--team"},
		code: ending.Code(ending.Usage), stderr: []string{"stop takes --all or --team, not both"}},
	{name: "stop NAMES --all is names or --all", args: []string{"stop", "builder", "e2e", "--all"}, flags: []string{"--all"},
		code: ending.Code(ending.Usage), stderr: []string{"stop takes agent names, or --all, or --team, and not more than one of them"}},
}

// Each of stop's flag refusals holds through the binary, in parallel.
//
// What it costs when this fails: stop builder --all stands the whole fleet down, or picks one of
// the two at random.
func TestStopsFlagsAreRefusedAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, stopFlagRows)
}

// stopTeam is a fleet machine whose project tidy runs a team of three in the fake tmux, lead,
// builder and e2e (the two reporting to the lead), and with ops a fourth agent, ops, alone in a
// team of its own (a team of one has no lead): its env, its runner and the agents' folder.
func stopTeam(t *testing.T, ops bool) (map[string]string, func(args ...string) clitest.Result, string) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--team", "3", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	team := []string{"lead", "builder", "e2e"}
	if ops {
		editFile(t, filepath.Join(dir, "skein.toml"), func(s string) string {
			s = strings.Replace(s, "cap      = 3", "cap      = 4", 1)
			s = strings.Replace(s, "share = 1.0", "share = 0.75", 1)
			s = strings.Replace(s, "[agents]\n", "[teams.ops]\nshare = 0.25\n\n[agents]\n", 1)
			return s + "ops       = { kind = \"builder\", team = \"ops\", repo = \"me/tidy\" }\n"
		})
		team = append(team, "ops")
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	for _, a := range team {
		pushed(t, filepath.Join(agents, a))
	}
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	for range len(team) {
		if r := run("up", "--apply"); r.Code != 0 {
			t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
		}
	}
	if n := strings.Count(calls(t, env), "new-session"); n != len(team) {
		t.Fatalf("%d of the %d started:\n%s", n, len(team), calls(t, env))
	}
	return env, run, agents
}

// killed is which of agents the fake tmux closed, in the order it closed them.
func killed(t *testing.T, env map[string]string, agents ...string) []string {
	t.Helper()
	c := calls(t, env)
	type at struct {
		name string
		i    int
	}
	var got []at
	for _, a := range agents {
		if i := strings.Index(c, "kill-session -t =tidy_"+a); i >= 0 {
			got = append(got, at{a, i})
		}
	}
	for i := range got {
		for j := i + 1; j < len(got); j++ {
			if got[j].i < got[i].i {
				got[i], got[j] = got[j], got[i]
			}
		}
	}
	var out []string
	for _, g := range got {
		out = append(out, g.name)
	}
	return out
}

// stop's behaviours as rows, each on a fleet of its own in the fake tmux, the fake
// runtime and the hooks a stand-down is read through:
//   - a name stands that one down clean, and closes no other;
//   - two names stand each down on its own, and one refused for unsaved work does not hold the
//     other back;
//   - --all closes the reports before the lead they report to, and ends on one summary, refused,
//     when any was refused;
//   - --team stops that team's agents and no other's;
//   - --wait 1s on a session that never reads its request is refused, saying it has not settled.
//
// What it costs when this fails: a stop of two leaves both running for one's unsaved file, a lead
// is closed while its reports still save their work, or stop --team takes the whole fleet down.
func TestStopsBehavioursAreRows(t *testing.T) {
	t.Parallel()
	for _, r := range []struct {
		name string
		row  func(t *testing.T)
	}{
		{"a name stands one down clean", stopOneClean},
		{"two names stand each down on its own", stopTwoNames},
		{"--all closes leaves before leads, one summary, ends refused", stopAllLeavesFirst},
		{"--team stops only that team", stopTeamOnly},
		{"--wait 1s on a session that never settles ends refused", stopWaitNeverSettles},
	} {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			r.row(t)
		})
	}
}

// stopOneClean is the row "a name stands one down clean".
func stopOneClean(t *testing.T) {
	env, run, _ := stopTeam(t, false)
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("stop", "builder", "--apply", "--wait", "20s")
	if r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder", "e2e"), " "); got != "builder" {
		t.Errorf("closed %q, want builder alone", got)
	}
}

// stopTwoNames is the row "two names stand each down on its own".
func stopTwoNames(t *testing.T) {
	env, run, agents := stopTeam(t, false)
	if err := os.WriteFile(filepath.Join(agents, "builder", "wip.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("stop", "builder", "e2e", "--apply", "--wait", "20s")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "1 stood down clean, 1 refused") || !strings.Contains(r.Out(), "builder  left running: 1 changed path not committed (R3)") {
		t.Fatalf("exit %d, want refused with e2e stood down and builder refused:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder", "e2e"), " "); got != "e2e" {
		t.Errorf("closed %q, want e2e alone: the refused builder holds nothing back and is not closed", got)
	}
}

// stopAllLeavesFirst is the row "--all closes leaves before leads, one summary, ends refused".
func stopAllLeavesFirst(t *testing.T) {
	env, run, agents := stopTeam(t, false)
	dry := run("stop", "--all")
	if out := dry.Out(); dry.Code != 0 || strings.Index(out, "e2e to stand down") > strings.Index(out, "lead to stand down") ||
		strings.Index(out, "builder to stand down") > strings.Index(out, "lead to stand down") {
		t.Fatalf("the dry run, leaves first: exit %d:\n%s", dry.Code, out)
	}
	if err := os.WriteFile(filepath.Join(agents, "builder", "wip.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("stop", "--all", "--apply", "--wait", "20s")
	if r.Code != ending.Code(ending.Refused) || strings.Count(r.Out(), "stood down clean,") != 1 || !strings.Contains(r.Out(), "2 stood down clean, 1 refused, 0 not running") {
		t.Fatalf("exit %d, want refused and one summary:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder", "e2e"), " "); got != "e2e lead" {
		t.Errorf("closed %q, want e2e then lead, builder left running", got)
	}
}

// stopTeamOnly is the row "--team stops only that team".
func stopTeamOnly(t *testing.T) {
	env, run, _ := stopTeam(t, true)
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("stop", "--team", "ops", "--apply", "--wait", "20s")
	if r.Code != 0 || !strings.Contains(r.Out(), "1 stood down clean, 0 refused") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder", "e2e", "ops"), " "); got != "ops" {
		t.Errorf("closed %q, want ops alone", got)
	}
}

// stopWaitNeverSettles is the row "--wait 1s on a session that never settles ends refused".
func stopWaitNeverSettles(t *testing.T) {
	env, run, _ := stopTeam(t, false)
	r := run("stop", "builder", "--apply", "--wait", "1s") // no hooks: the request is never read
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder has not settled in 1s") || !strings.Contains(r.Out(), "the request was not delivered") {
		t.Fatalf("exit %d, want refused saying builder has not settled:\n%s", r.Code, r.Out())
	}
	if got := killed(t, env, "builder"); len(got) != 0 {
		t.Errorf("closed %v, and the builder had not settled", got)
	}
}

// A dry run holds nothing (R1): stop builder writes no file in skein's state folder and no
// line in the fleet's run log, so no plan says builder is held after it; stop builder --apply
// holds builder down in the fleet's database, and the next up --apply releases it.
//
// What it costs when this fails: a dry run of stop holds an agent down that nobody stopped, and
// a watch leaves it down until a person finds out why.
func TestADryStopHoldsNothing(t *testing.T) {
	t.Parallel()
	env, run, _ := stopTeam(t, false)
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	held := func() bool { return strings.Contains(run("plan").Out(), "held down by skein stop") }
	enginetest.Settled(t, env)
	before, led := tree(t, state), enginetest.Ledger(t, env, "tidy")
	if r := run("stop", "builder"); r.Code != 0 {
		t.Fatalf("the dry run: exit %d:\n%s", r.Code, r.Out())
	}
	if wrote := dryWrote(before, tree(t, state), led, enginetest.Ledger(t, env, "tidy")); len(wrote) != 0 {
		t.Errorf("the dry run wrote %v, want nothing", wrote)
	}
	if held() {
		t.Fatal("a plan says builder is held after the dry run")
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	if r := run("stop", "builder", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if !held() {
		t.Fatal("no plan says builder is held after --apply")
	}
	if r := run("up", "--apply"); r.Code != 0 {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if held() {
		t.Error("the next up --apply did not release builder")
	}
}

// dryWrote is what a dry run wrote, from the state folder's files and the
// fleet's run log before it and after: each file that changed but the
// databases, which the Engine's one writer keeps and a kept fleet's rounds
// write on their own at any time, and each run log line that is not a
// round's. A write of the run's own lands in a file or, through the
// Engine, in a line; a hold it made is the plan's to say.
func dryWrote(before, after map[string]string, ledBefore, ledAfter string) []string {
	var wrote []string
	for p, sum := range after {
		if before[p] != sum && !strings.HasSuffix(p, ".duckdb") && !strings.HasSuffix(p, ".duckdb.wal") {
			wrote = append(wrote, p)
		}
	}
	seen := map[string]bool{}
	for l := range strings.SplitSeq(ledBefore, "\n") {
		seen[l] = true
	}
	for l := range strings.SplitSeq(ledAfter, "\n") {
		if l != "" && !seen[l] && !strings.Contains(l, `"by":"`+plan.BySkein+`"`) {
			wrote = append(wrote, "run log: "+l)
		}
	}
	slices.Sort(wrote)
	return wrote
}

// dryWrote names a file the run wrote and a run log line it wrote, and
// nothing of what a kept fleet's rounds write beside it: the databases and
// the rounds' own lines.
//
// What it costs when this fails: TestADryStopHoldsNothing passes a dry run
// that writes, or fails on a round of the Engine's that ran beside it.
func TestDryWroteIsTheRunsOwnWritesAlone(t *testing.T) {
	t.Parallel()
	before := map[string]string{"_machine/machine.duckdb.wal": "a", "tidy/fleet.duckdb": "a", "tidy/builder/standdown.json": "a"}
	round := `{"action":"watch","by":"` + plan.BySkein + `"}`
	rounds := map[string]string{"_machine/machine.duckdb.wal": "b", "tidy/fleet.duckdb": "b", "tidy/builder/standdown.json": "a"}
	if got := dryWrote(before, rounds, "", round+"\n"+round+"\n"); len(got) != 0 {
		t.Errorf("the rounds' writes alone: %v, want none", got)
	}
	own := map[string]string{"_machine/machine.duckdb.wal": "a", "tidy/fleet.duckdb": "a", "tidy/builder/standdown.json": "b", "tidy/builder/wake": "c"}
	asked := `{"action":"requested","agent":"builder"}`
	want := []string{"run log: " + asked, "tidy/builder/standdown.json", "tidy/builder/wake"}
	if got := dryWrote(before, own, round+"\n", round+"\n"+asked+"\n"); !slices.Equal(got, want) {
		t.Errorf("the run's own writes: %v, want %v", got, want)
	}
}

// editFile writes file again as f makes it from what it holds.
func editFile(t *testing.T, file string, f func(string) string) {
	t.Helper()
	b, err := os.ReadFile(file) //nolint:gosec // the test's own roster
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(f(string(b))), 0o600); err != nil {
		t.Fatal(err)
	}
}
