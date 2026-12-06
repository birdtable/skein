package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #3475 through the binary: skein prune's dry run names the folder of an
// agent no roster names and deletes nothing (R1); prune --apply deletes it
// and keeps the roster agent's folder.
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
	r := clitest.RunIn(t, dir, env, "prune")
	if _, err := os.Stat(gone); r.Code != 0 || err != nil || !strings.Contains(r.Out(), "no roster names gone") || !strings.Contains(r.Out(), "skein prune --apply") {
		t.Fatalf("dry run: exit %d, gone's file %v:\n%s", r.Code, err, r.Out())
	}
	r = clitest.RunIn(t, dir, env, "prune", "--apply")
	if _, err := os.Stat(filepath.Join(agents, "gone")); r.Code != 0 || !os.IsNotExist(err) || !strings.Contains(r.Out(), "pruned") {
		t.Fatalf("apply: exit %d, gone's folder %v:\n%s", r.Code, err, r.Out())
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("the roster agent's recent scratch went: %v", err)
	}
}
