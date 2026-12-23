package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// The binary: skein prune names the folder of an agent no roster names and,
// with no terminal to ask at, exits 2 naming --yes and deletes nothing (R1);
// --dry-run lists it and exits 0; an agent is refused; prune --apply and
// prune --yes delete it and keep the roster agent's folder.
//
// What it costs when this fails: a dry run deletes an agent's folder, or
// the disk fills with folders of agents long gone, as it did on 16 Nov.
func TestPruneDeletesAnOrphanOnlyOnApply(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(setupRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"XDG_STATE_HOME": t.TempDir(), "XDG_DATA_HOME": t.TempDir(), "XDG_CONFIG_HOME": t.TempDir()}
	agents := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents")
	gone, kept := filepath.Join(agents, "gone", "scratch", "notes.md"), filepath.Join(agents, "builder", "scratch", "draft.md")
	for _, p := range []string{gone, kept} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	agent := maps.Clone(env)
	agent["SKEIN_AGENT"] = "builder"
	for _, c := range []struct {
		env  map[string]string
		args []string
		code int
		says string
	}{
		{env, []string{"prune"}, 2, "skein prune --yes"},
		{env, []string{"prune"}, 2, "reason: needs_yes · retry: no"},
		{env, []string{"prune", "--dry-run"}, 0, "no roster names gone"},
		{agent, []string{"prune", "--yes"}, 5, "builder is an agent"},
	} {
		r := clitest.RunIn(t, dir, c.env, c.args...)
		if _, err := os.Stat(gone); r.Code != c.code || err != nil || !strings.Contains(r.Out(), c.says) {
			t.Fatalf("%v: exit %d, want %d, gone's file %v:\n%s", c.args, r.Code, c.code, err, r.Out())
		}
	}
	for _, yes := range []string{"--apply", "--yes"} {
		if err := os.MkdirAll(filepath.Dir(gone), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(gone, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		r := clitest.RunIn(t, dir, env, "prune", yes)
		if _, err := os.Stat(filepath.Join(agents, "gone")); r.Code != 0 || !os.IsNotExist(err) || !strings.Contains(r.Out(), "pruned") {
			t.Fatalf("%s: exit %d, gone's folder %v:\n%s", yes, r.Code, err, r.Out())
		}
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("the roster agent's recent scratch went: %v", err)
	}
}
