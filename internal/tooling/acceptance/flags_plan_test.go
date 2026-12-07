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
	p, err := filepath.Abs(filepath.Join("..", "..", "formation", "testdata", "acme.toml"))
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
		{name: "plan on acme ends failed and counts what it would do", engine: true, args: []string{"plan", "--file", file}, flags: []string{"--file"},
			code: ending.Code(ending.Failed), stdout: []string{"plan acme: 0 to start, 3 queued"}},
		{name: "plan --json is schema 1 and ends failed", engine: true, args: []string{"plan", "--json", "--file", file}, flags: []string{"--json"},
			code: ending.Code(ending.Failed), stdout: []string{`"schema": 1`, `"project": "acme"`}},
		{name: "plan --capacity with no machine.toml ends not ready", args: []string{"plan", "--capacity", "mini", "--file", file}, flags: []string{"--capacity"},
			code: ending.Code(ending.NotReady), stderr: []string{"no machine.toml, so no profile to plan for"}},
	}
}

// Plan's forms hold through the binary, each in a folder of its own, and
// leave nothing behind (R1).
//
// What it costs when this fails: a script reads "the roster differs" as
// success, or a plan writes what only --apply may.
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
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	for _, args := range [][]string{{"setup", "--apply"}, {"up", "--apply"}} {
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
	for _, args := range [][]string{{"plan"}, {"plan", "--json"}} {
		r := run(args...)
		if r.Code != 0 || !strings.Contains(r.Out(), "0 to start") && !strings.Contains(r.Out(), `"schema": 1`) {
			t.Errorf("%v: exit %d, want 0 for a roster that matches what runs:\n%s", args, r.Code, r.Out())
		}
	}
	for i, w := range watched {
		after := tree(t, w)
		for p, sum := range after {
			if before[i][p] != sum && !derived(p) {
				t.Errorf("a plan changed %s", filepath.Join(w, p))
			}
		}
		for p := range before[i] {
			if _, ok := after[p]; !ok && !derived(p) {
				t.Errorf("a plan removed %s", filepath.Join(w, p))
			}
		}
	}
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
	if err := os.WriteFile(filepath.Join(cfg, "machine.toml"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"plan", "--capacity", "mini", "--file", acmeRoster()}, {"plan", "--capacity", "mini", "--json", "--file", acmeRoster()}} {
		r := clitest.RunIn(t, t.TempDir(), env, args...)
		if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "mini") || !strings.Contains(r.Out(), "unread") {
			t.Errorf("%v: exit %d, want failed naming the profile and the unread cost:\n%s", args, r.Code, r.Out())
		}
	}
}

// derived is the index under the state folder: a cache of what was read,
// which every read refreshes and no one reads as the project's.
func derived(p string) bool {
	return strings.HasPrefix(filepath.ToSlash(p), "skein/index/")
}
