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

// readerFleet is twoHomes with the account guard on and the builder on the
// default home, which the switcher manages where there is one; cswap is the
// switcher's folder to read, "" for none on this machine.
func readerFleet(t *testing.T, cswap string) (map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	_, _, env, run := twoHomes(t)
	env["SKEIN_CSWAP_DIR"] = cswap
	if cswap == "" {
		env["SKEIN_CSWAP_DIR"] = filepath.Join(t.TempDir(), "no-cswap")
	}
	env["CLAUDE_CONFIG_DIR"] = ""
	env["HOME"] = clitest.SignedIn(t, t.TempDir())
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	if err := os.WriteFile(mt, enginetest.Machine("[guards]\naccount = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return env, run
}

// Ruling 51 through start: on a machine with no account switcher no reader
// is declared, so the account guard does not apply, and the plan says so
// and the start goes ahead; with cswap declared and its usage table gone,
// the start fails naming cache/usage.json, and nothing
// starts. The two are not swapped.
//
// What it costs when this fails: a machine with no switcher can start
// nothing, or a switcher that lost its usage lets a start onto a spent
// account.
func TestTheAccountGuardAppliesOnlyWhereAReaderIsDeclared(t *testing.T) {
	t.Parallel()
	t.Run("no reader declared", func(t *testing.T) {
		t.Parallel()
		env, run := readerFleet(t, "")
		if r := run("agent", "start", "builder-1", "--json", "--dry-run"); r.Code != 0 || !strings.Contains(r.Stdout, `"not_applicable": true`) ||
			!strings.Contains(r.Stdout, "not applicable: no reader declared (no account switcher on this machine)") {
			t.Fatalf("the plan: exit %d:\n%s", r.Code, r.Out())
		}
		if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
			t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
		}
		if _, err := os.Stat(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_builder-1")); err != nil {
			t.Errorf("no session started: %v", err)
		}
	})
	t.Run("a declared reader with no usage table", func(t *testing.T) {
		t.Parallel()
		env, run := readerFleet(t, "")
		fullAccounts(t, env)
		if err := os.Remove(filepath.Join(env["SKEIN_CSWAP_DIR"], "cache", "usage.json")); err != nil {
			t.Fatal(err)
		}
		r := run("agent", "start", "builder-1", "--apply")
		if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "cache/usage.json") || strings.Contains(r.Out(), "not applicable") {
			t.Fatalf("start: exit %d, want failed naming cache/usage.json:\n%s", r.Code, r.Out())
		}
		if _, err := os.Stat(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_builder-1")); err == nil {
			t.Error("a session started on an unread account")
		}
	})
}
