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

// acmeRoster is the fixture roster by its absolute path, for a row built
// before any test runs.
func acmeRoster() string {
	p, err := filepath.Abs(filepath.Join("..", "..", "app", "rostertree", "testdata", "acme.toml"))
	if err != nil {
		panic(err)
	}
	return p
}

// planFlagRows are plan's forms on the acme fixture, none of which needs a
// machine. Every row is a dry run, so the runner fails one that leaves a file
// (R1).
func planFlagRows() []flagRow {
	file := acmeRoster()
	return []flagRow{
		{name: "plan on acme ends done and counts what it would do", engine: true, args: []string{"fleet", "start", "-n", "--file", file}, flags: []string{"--file"},
			stdout: []string{"plan acme: 0 to start, 3 queued"}},
		{name: "plan --json says each agent and the plan, and ends done", engine: true, args: []string{"fleet", "start", "-n", "--json", "--file", file}, flags: []string{"--json"},
			stdout: []string{`"fleet": "acme"`, `"result": "queued"`, `"plan": {`, `"schema": 1`, `"project": "acme"`}},
		{name: "plan --capacity with no machine.toml ends not ready", args: []string{"doctor", "--capacity", "mini", "--file", file}, flags: []string{"--capacity"},
			code: ending.Code(ending.NotReady), stderr: []string{"no machine.toml, so no profile to plan for"}},
	}
}

// Plan's forms hold through the binary, each in a folder of its own, and
// leave nothing behind (R1).
//
// What it costs when this fails: a script reads a plan with work in it
// as a failure, or a plan writes what only a run may.
func TestPlansFlagsAreRowsThatExitAsTheySay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, planFlagRows())
}

// A roster that matches what runs plans nothing and exits 0, and a plan of
// either form leaves the folder and every folder the run was given as it was,
// byte for byte (R1).
//
// What it costs when this fails: a settled fleet reads as drifting, or a dry
// run appends to the ledger or the spool.
func TestPlanOfASettledFleetExitsZeroAndWritesNothing(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	for _, args := range [][]string{{"fleet", "init", "--apply"}, {"fleet", "start", "--apply"}} {
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	enginetest.Settled(t, env)
	watched := []string{dir, env["XDG_DATA_HOME"], env["XDG_STATE_HOME"], env["XDG_CONFIG_HOME"], env["CLAUDE_CONFIG_DIR"]}
	before := make([]map[string]string, len(watched))
	for i, w := range watched {
		before[i] = tree(t, w)
	}
	ledger := len(lines(enginetest.Ledger(t, env, "tidy")))
	for _, args := range [][]string{{"fleet", "start", "-n"}, {"fleet", "start", "-n", "--json"}} {
		r := run(args...)
		if r.Code != 0 || !strings.Contains(r.Out(), "0 to start") && !strings.Contains(r.Out(), `"schema": 1`) {
			t.Errorf("%v: exit %d, want 0 for a roster that matches what runs:\n%s", args, r.Code, r.Out())
		}
	}
	// a dry run's line would be its person's: the Engine's rounds write their own
	for _, l := range lines(enginetest.Ledger(t, env, "tidy"))[ledger:] {
		if strings.Contains(l, `"by":"operator"`) {
			t.Errorf("a plan wrote a ledger line: %s", l)
		}
	}
	for i, w := range watched {
		after := tree(t, w)
		if w == env["XDG_STATE_HOME"] {
			dropRounds(before[i])
			dropRounds(after)
		}
		for p, sum := range after {
			if before[i][p] != sum {
				t.Errorf("a plan changed %s", filepath.Join(w, p))
			}
		}
		for p := range before[i] {
			if _, ok := after[p]; !ok {
				t.Errorf("a plan removed %s", filepath.Join(w, p))
			}
		}
	}
}

// dropRounds takes out of a state folder's tree what the Engine writes beside
// any command (engineWrites).
func dropRounds(files map[string]string) {
	for p := range files {
		if engineWrites(p) {
			delete(files, p)
		}
	}
}

// engineWrites is whether rel, a path under XDG_STATE_HOME, is a file a
// running Engine writes beside any command: the machine's database, and
// tidy's, its watch's log and when its last round ran, with the temp file that
// is written through. Every other file there is a command's to answer for.
func engineWrites(rel string) bool {
	rel = filepath.ToSlash(rel)
	switch rel {
	case "skein/_machine/machine.duckdb", "skein/_machine/machine.duckdb.wal",
		"skein/tidy/fleet.duckdb", "skein/tidy/fleet.duckdb.wal", "skein/tidy/watch.log", "skein/tidy/last-round":
		return true
	}
	name, ok := strings.CutPrefix(rel, "skein/tidy/")
	return ok && lastRoundTemp(name)
}

// lastRoundTemp is whether base is the temp file a round writes last-round
// through, there for a moment before it takes that name.
func lastRoundTemp(base string) bool {
	return strings.HasPrefix(base, ".last-round.") && strings.HasSuffix(base, ".tmp") && !strings.Contains(base, "/")
}

// --capacity with a profile in machine.toml prints the profile's table, and a
// role with no sample, which is any role while no agent of it runs, makes it
// end failed and say it is unread (R5): there is no cap to write from a guess.
//
// What it costs when this fails: a person writes a machine cap into
// machine.toml from a number nobody measured.
func TestPlanCapacityNeedsASampleOfEveryRole(t *testing.T) {
	t.Parallel()
	_, env, _ := fleetMachine(t)
	cfg := filepath.Join(env["XDG_CONFIG_HOME"], "skein")
	if err := os.MkdirAll(cfg, 0o750); err != nil {
		t.Fatal(err)
	}
	profile := "[profiles.mini]\nram = \"16GB\"\ncores = 8\nreserve = \"2GB\"\nheadroom = 0.2\n"
	if err := os.WriteFile(filepath.Join(cfg, "machine.toml"), enginetest.Machine(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"doctor", "--capacity", "mini", "--file", acmeRoster()}, {"doctor", "--capacity", "mini", "--json", "--file", acmeRoster()}} {
		r := clitest.RunIn(t, t.TempDir(), env, args...)
		if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "mini") || !strings.Contains(r.Out(), "unread") {
			t.Errorf("%v: exit %d, want failed naming the profile and the unread cost:\n%s", args, r.Code, r.Out())
		}
	}
}
