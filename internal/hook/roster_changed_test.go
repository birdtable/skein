package hook

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-gitrun/gitenv/gittest"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The gate judges the roster only when the push changes a roster file: a
// run log pushed on a base whose roster no longer loads goes through, a
// roster the push breaks is refused, and a kind the push changes that loads
// goes through.
//
// What it costs when this fails: a seat on a stale base can't land its run
// log for a roster it never touched, or a broken roster reaches main.
func TestTheGateJudgesTheRosterOnlyWhenThePushChangesIt(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	home := filepath.Join(root, "home")
	if err := os.CopyFS(home, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	gittest.Init(t, home)
	gittest.Commit(t, home, "good")
	dirs := paths.Dirs{State: filepath.Join(root, "state"), Config: filepath.Join(root, "config")}
	if _, err := registry.Register(dirs, "acme", filepath.Join(home, "skein.toml"), time.Now()); err != nil {
		t.Fatal(err)
	}
	clone := func(name string) string {
		dir := filepath.Join(root, name)
		gittest.Clone(t, home, dir, 0)
		for _, d := range []string{home, dir} {
			gittest.SetConfig(t, d, "remote.origin.url", "https://example.com/acme/hq.git")
		}
		return dir
	}
	push := func(dir string) (bool, error) {
		return pushedRoster(context.Background(), dirs, rosterOf{"acme", filepath.Join(home, "skein.toml")}, dir, "HEAD", false)
	}

	broken := clone("broken")
	appendTo(t, filepath.Join(broken, "skein.toml"), "\nnot_a_key_anywhere = 1\n")
	gittest.Commit(t, broken, "break the roster")
	if fleet, err := push(broken); !fleet || err == nil {
		t.Errorf("a push that breaks skein.toml went through: fleet %v, %v", fleet, err)
	}

	kind := clone("kind")
	appendTo(t, filepath.Join(kind, "kinds", "builder.toml"), "\n# a comment\n")
	gittest.Commit(t, kind, "touch a kind")
	if fleet, err := push(kind); !fleet || err != nil {
		t.Errorf("a kind change that loads was refused: fleet %v, %v", fleet, err)
	}

	appendTo(t, filepath.Join(home, "skein.toml"), "\nnot_a_key_anywhere = 1\n")
	gittest.Commit(t, home, "a base whose roster does not load")
	runlog := clone("runlog")
	if err := os.MkdirAll(filepath.Join(runlog, "docs", "runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	appendTo(t, filepath.Join(runlog, "docs", "runs", "2026-01-02.md"), "NOW (builder-2): 10:00Z a line\n")
	gittest.Commit(t, runlog, "a run log line")
	if fleet, err := push(runlog); !fleet || err != nil {
		t.Errorf("a run log on a base whose roster does not load was refused: fleet %v, %v", fleet, err)
	}
}

func appendTo(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
