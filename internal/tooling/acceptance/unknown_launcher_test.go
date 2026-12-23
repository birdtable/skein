package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// launcherRoster is one builder on launcher, the roster's own key.
func launcherRoster(launcher string) string {
	return `project  = "tidy"
skein    = "0.1"
launcher = "` + launcher + `"
cap      = 2

[agents]
builder-2 = { kind = "builder", repo = "me/tidy" }
`
}

// launcherMachine is fleetMachine after init, with files written: by name,
// in the roster's folder, or machine.toml in the machine's config folder.
func launcherMachine(t *testing.T, files map[string]string) func(args ...string) clitest.Result {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	for name, text := range files {
		path := filepath.Join(dir, name)
		if name == "machine.toml" {
			path = filepath.Join(env["XDG_CONFIG_HOME"], "skein", name)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return run
}

// A launcher this build does not have, such as one an earlier build had,
// is refused by check and by plan as any name skein does not know,
// in the roster and in a kind's file, through the binary: the name in the
// refusal is the one the person wrote. A machine.toml that keeps a table
// this build does not read is warned of by check, at its line, and blocks
// nothing: plan says what it said without it.
//
// What it costs when this fails: a roster written for a launcher that is
// gone plans starts that go nowhere, or an old machine.toml table stops
// every project on the machine, or switches something on.
func TestALauncherThisBuildDoesNotHaveIsRefusedAndAnOldTableBlocksNothing(t *testing.T) {
	t.Parallel()
	const refused = `launcher "screen" is not one of tmux, superset, orca, claude`
	for name, files := range map[string]map[string]string{
		"the roster's launcher": {"skein.toml": launcherRoster("screen")},
		"a kind's launcher":     {"skein.toml": launcherRoster("tmux"), "kinds/builder.toml": "launcher = \"screen\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := launcherMachine(t, files)
			for _, cmd := range [][]string{{"fleet", "check"}, {"fleet", "start", "-n"}} {
				if r := run(cmd...); r.Code == 0 || !strings.Contains(flat(r.Out()), refused) {
					t.Errorf("%s: exit %d, want refused with %q:\n%s", cmd, r.Code, refused, r.Out())
				}
			}
		})
	}
	t.Run("an old machine.toml table", func(t *testing.T) {
		t.Parallel()
		roster := map[string]string{"skein.toml": launcherRoster("tmux"), "machine.toml": "cap = 4\n"}
		old := map[string]string{"skein.toml": launcherRoster("tmux"), "machine.toml": "cap = 4\n[runner]\nallow_host = true\n"}
		without, with := launcherMachine(t, roster), launcherMachine(t, old)
		if r := with("fleet", "check"); r.Code != 0 || !strings.Contains(r.Out(), "machine.toml:2: runner is not a key skein knows") {
			t.Errorf("check: exit %d, want 0 and the warning at line 2:\n%s", r.Code, r.Out())
		}
		a, b := without("fleet", "start", "-n"), with("fleet", "start", "-n")
		if a.Code != b.Code || strings.Contains(b.Out(), "error: ") && strings.Contains(b.Out(), "runner") {
			t.Errorf("the old table changed the plan: exit %d, want %d:\n%s", b.Code, a.Code, b.Out())
		}
	})
}
