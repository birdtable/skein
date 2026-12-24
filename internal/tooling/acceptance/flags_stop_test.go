package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// stopFlagRows are stop's refusals of its flags, each through the binary with its exit code and
// words (hard rule 12). None needs a roster: stop refuses these before it opens one.
var stopFlagRows = []flagRow{
	{name: "stop NAME --team is one or the other", args: []string{"agent", "stop", "builder", "--team", "core", "--dry-run"}, flags: []string{"--team"},
		code: ending.Code(ending.Usage), stderr: []string{"stop takes agents' names or --team, not both"}},
	{name: "stop NAMES --team is names or --team", args: []string{"agent", "stop", "builder", "e2e", "--team", "core", "--dry-run"}, flags: []string{"--team"},
		code: ending.Code(ending.Usage), stderr: []string{"stop takes agents' names or --team, not both"}},
	{name: "stop with neither says what it needs", args: []string{"agent", "stop", "--dry-run"}, flags: []string{"stop"},
		code: ending.Code(ending.Usage), stderr: []string{"skein agent stop: name an agent. The whole fleet is: skein fleet stop", "reason: no_name"}},
	{name: "stop with an empty name stops nobody", args: []string{"agent", "stop", ""}, flags: []string{"stop"},
		code: ending.Code(ending.Usage), stderr: []string{"skein agent stop: the agent's name is empty. Name one.", "reason: no_name"}},
	{name: "stop with an empty team stops nobody", args: []string{"agent", "stop", "--team", ""}, flags: []string{"--team"},
		code: ending.Code(ending.Usage), stderr: []string{"skein agent stop: the team's name is empty. Name one.", "reason: no_name"}},
	{name: "stop --all is the fleet's, and is refused", args: []string{"stop", "--all"}, flags: []string{"--all"},
		code: ending.Code(ending.Usage), stdout: []string{"now skein fleet stop"}},
	{name: "fleet stop takes no agent", args: []string{"fleet", "stop", "builder", "--dry-run"}, flags: []string{"stop"},
		code: ending.Code(ending.Usage), stderr: []string{`unknown command "builder" for "skein fleet stop"`}},
	{name: "fleet stop takes no team", args: []string{"fleet", "stop", "--team", "core", "--dry-run"}, flags: []string{"--team"},
		code: ending.Code(ending.Usage), stderr: []string{"unknown flag: --team"}},
}

// Each of stop's flag refusals holds through the binary, in parallel.
//
// What it costs when this fails: stop builder --team stands the whole fleet down, or picks one of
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
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--agents", "3", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	team := []string{"lead", "builder-1", "e2e"}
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
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	for range len(team) {
		if r := run("fleet", "start", "--apply"); r.Code != 0 {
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
//   - fleet stop closes the reports before the lead they report to, and ends on one summary, refused,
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
		{"fleet stop closes leaves before leads, one summary, ends refused", stopAllLeavesFirst},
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
	r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s")
	if r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder-1", "e2e"), " "); got != "builder-1" {
		t.Errorf("closed %q, want builder-1 alone", got)
	}
}

// stopTwoNames is the row "two names stand each down on its own".
func stopTwoNames(t *testing.T) {
	env, run, agents := stopTeam(t, false)
	if err := os.WriteFile(filepath.Join(agents, "builder-1", "wip.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("agent", "stop", "builder-1", "e2e", "--apply", "--wait", "20s")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "1 stood down clean, 1 refused") || !strings.Contains(r.Out(), "builder-1  left running: 1 changed path not committed (R3)") {
		t.Fatalf("exit %d, want refused with e2e stood down and builder-1 refused:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder-1", "e2e"), " "); got != "e2e" {
		t.Errorf("closed %q, want e2e alone: the refused builder-1 holds nothing back and is not closed", got)
	}
}

// stopAllLeavesFirst is the row "fleet stop closes leaves before leads, one summary, ends refused".
func stopAllLeavesFirst(t *testing.T) {
	env, run, agents := stopTeam(t, false)
	dry := run("fleet", "stop", "--dry-run")
	if out := dry.Out(); dry.Code != 0 || strings.Index(out, "e2e to stand down") > strings.Index(out, "lead to stand down") ||
		strings.Index(out, "builder-1 to stand down") > strings.Index(out, "lead to stand down") {
		t.Fatalf("the dry run, leaves first: exit %d:\n%s", dry.Code, out)
	}
	if err := os.WriteFile(filepath.Join(agents, "builder-1", "wip.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("fleet", "stop", "--apply", "--wait", "20s")
	if r.Code != ending.Code(ending.Refused) || strings.Count(r.Out(), "stood down clean,") != 1 || !strings.Contains(r.Out(), "2 stood down clean, 1 refused, 0 not running") {
		t.Fatalf("exit %d, want refused and one summary:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder-1", "e2e"), " "); got != "e2e lead" {
		t.Errorf("closed %q, want e2e then lead, builder-1 left running", got)
	}
}

// stopTeamOnly is the row "--team stops only that team".
func stopTeamOnly(t *testing.T) {
	env, run, _ := stopTeam(t, true)
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r := run("agent", "stop", "--team", "ops", "--apply", "--wait", "20s")
	if r.Code != 0 || !strings.Contains(r.Out(), "1 stood down clean, 0 refused") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if got := strings.Join(killed(t, env, "lead", "builder-1", "e2e", "ops"), " "); got != "ops" {
		t.Errorf("closed %q, want ops alone", got)
	}
}

// stopWaitNeverSettles is the row "--wait 1s on a session that never settles ends refused".
func stopWaitNeverSettles(t *testing.T) {
	env, run, _ := stopTeam(t, false)
	r := run("agent", "stop", "builder-1", "--apply", "--wait", "1s") // no hooks: the request is never read
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder-1 has not settled in 1s") || !strings.Contains(r.Out(), "the request was not delivered") {
		t.Fatalf("exit %d, want refused saying builder-1 has not settled:\n%s", r.Code, r.Out())
	}
	if got := killed(t, env, "builder-1"); len(got) != 0 {
		t.Errorf("closed %v, and the builder-1 had not settled", got)
	}
}

// A dry run holds nothing (R1): stop builder writes nothing in skein's state folder, so
// no plan says builder is held after it; stop builder --apply holds builder down in the fleet's
// database, and the next up --apply releases it.
//
// What it costs when this fails: a dry run of stop holds an agent down that nobody stopped, and
// a watch leaves it down until a person finds out why.
func TestADryStopHoldsNothing(t *testing.T) {
	t.Parallel()
	env, run, _ := stopTeam(t, false)
	state := env["XDG_STATE_HOME"]
	held := func() bool {
		return strings.Contains(run("fleet", "start", "-n").Out(), "held down by skein agent stop")
	}
	enginetest.Settled(t, env)
	before := tree(t, state)
	if r := run("agent", "stop", "builder-1", "--dry-run"); r.Code != 0 {
		t.Fatalf("the dry run: exit %d:\n%s", r.Code, r.Out())
	}
	// the Engine's rounds write beside the dry run; the plan below says it held nothing
	after := tree(t, state)
	dropRounds(before)
	dropRounds(after)
	var wrote []string
	for p, sum := range after {
		if before[p] != sum {
			wrote = append(wrote, p)
		}
	}
	if len(wrote) != 0 {
		t.Errorf("the dry run wrote %v, want nothing", wrote)
	}
	if held() {
		t.Fatal("a plan says builder-1 is held after the dry run")
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if !held() {
		t.Fatal("no plan says builder-1 is held after --apply")
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if held() {
		t.Error("the next up --apply did not release builder-1")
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
