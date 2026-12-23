package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A roster that writes [phases.build] is refused by check at the table's
// line, naming [states.build], and nothing of it is read: the agents it
// lists are not printed. One that writes [states.build] beside it is
// refused too, at the old table's line. The same rules under
// [states.build] alone check clean, so it is the old table's name that is
// refused, not what it holds.
//
// What it costs when this fails: a roster that still writes [phases] is
// gated by rules skein no longer reads, or by two tables at once with one
// quietly winning, and nobody is told which line to change.
func TestPhasesTableIsRefused(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("testdata", "states-refused", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	old := string(b)
	renamed := strings.Replace(old, "\n[phases.build]\n", "\n[states.build]\n", 1)
	if renamed == old {
		t.Fatalf("testdata/states-refused writes no [phases.build]:\n%s", old)
	}
	both := strings.Replace(old, "\n[phases.build]\n", "\n[states.build]\nroles = [\"*\"]\n\n[phases.build]\n", 1)
	check := func(roster string) (clitest.Result, string) {
		t.Helper()
		dir := t.TempDir()
		file := filepath.Join(dir, "skein.toml")
		if err := os.WriteFile(file, []byte(roster), 0o600); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"XDG_CONFIG_HOME": t.TempDir(), "XDG_STATE_HOME": t.TempDir()}
		return clitest.Run(t, env, "fleet", "check", "--file", file), file
	}
	for _, c := range []struct {
		name, roster, says string
	}{
		{"[phases.build] alone", old, ":13: [phases.build] is now [states.build]: write roles, repos, unattended, ask under [states.build]"},
		{"[phases.build] beside [states.build]", both, ":16: [phases.build] is now [states.build], and [states.build] is set too"},
	} {
		r, file := check(c.roster)
		if r.Code == 0 || !strings.Contains(r.Stderr, file+c.says) {
			t.Errorf("%s: exit %d, want refused with %q:\n%s", c.name, r.Code, file+c.says, r.Out())
		}
		if strings.Contains(r.Stdout, "builder") {
			t.Errorf("%s: the roster was read:\n%s", c.name, r.Stdout)
		}
	}
	if r, _ := check(renamed); r.Code != 0 {
		t.Errorf("the same rules under [states.build]: exit %d:\n%s", r.Code, r.Out())
	}
}
