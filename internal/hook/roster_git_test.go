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

// The roster is read from the commit pushed, in a clone other than the one
// the registry names, with the roster at the repo's root.
//
// What it costs when this fails: the gate loads the folder on disk, or no
// file at all, and a broken commit goes through.
func TestThePushedCommitsRosterIsTheOneLoaded(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home, other := filepath.Join(root, "home"), filepath.Join(root, "other")
	if err := os.CopyFS(home, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	gittest.Init(t, home)
	good := gittest.Commit(t, home, "good")
	gittest.Clone(t, home, other, 0)
	for _, d := range []string{home, other} {
		gittest.SetConfig(t, d, "remote.origin.url", "https://example.com/acme/hq.git")
	}
	dirs := paths.Dirs{State: filepath.Join(root, "state"), Config: filepath.Join(root, "config")}
	if _, err := registry.Register(dirs, "acme", filepath.Join(home, "skein.toml"), time.Now()); err != nil {
		t.Fatal(err)
	}
	read := func(commits bool) (bool, error) {
		return pushedRoster(context.Background(), dirs, rosterOf{"acme", filepath.Join(home, "skein.toml")}, other, "HEAD", commits)
	}
	if fleet, err := read(false); !fleet || err != nil {
		t.Fatalf("the good commit: fleet %v, %v", fleet, err)
	}
	f, err := os.OpenFile(filepath.Join(other, "skein.toml"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\nnot_a_key_anywhere = 1\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := read(true); err == nil {
		t.Error("a line that commits an uncommitted roster and pushes was let by")
	}
	if _, err := read(false); err != nil {
		t.Errorf("the file on disk was loaded, not the commit's: %v", err)
	}
	gittest.Commit(t, other, "bad")
	if fleet, err := read(false); !fleet || err == nil {
		t.Errorf("the bad commit loaded: fleet %v, %v", fleet, err)
	}
	if _, err := pushedRoster(context.Background(), dirs, rosterOf{"acme", filepath.Join(home, "skein.toml")}, filepath.Join(other, "agents"), good, false); err != nil {
		t.Errorf("a push from a folder below the root did not read the whole roster: %v", err)
	}
}

// A roster and a clone reached through a linked folder, as a temp folder
// under /var is /private/var on macOS, are the fleet's all the same: the
// repo's root git prints and the folders as named are compared by their
// real paths, either way round.
//
// What it costs when this fails: on a machine whose folders are reached
// through a link, the gate takes a push of the roster's repo for some
// other repo's and lets a roster that does not load through.
func TestARosterReachedThroughALinkedFolderIsTheFleets(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	target, link := filepath.Join(root, "real"), filepath.Join(root, "link")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("this system makes no symbolic link here: %v", err) //nolint:forbidigo // tests.admission.5: a system without symlinks has no linked folder to compare
	}
	home, other := filepath.Join(target, "home"), filepath.Join(target, "other")
	if err := os.CopyFS(home, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	gittest.Init(t, home)
	gittest.Commit(t, home, "good")
	gittest.Clone(t, home, other, 0)
	for _, d := range []string{home, other} {
		gittest.SetConfig(t, d, "remote.origin.url", "https://example.com/acme/hq.git")
	}
	dirs := paths.Dirs{State: filepath.Join(root, "state"), Config: filepath.Join(root, "config")}
	for _, c := range []struct{ name, file, dir string }{
		{"the roster by its link", filepath.Join(link, "home", "skein.toml"), other},
		{"the clone by its link", filepath.Join(home, "skein.toml"), filepath.Join(link, "other")},
		{"both by the link", filepath.Join(link, "home", "skein.toml"), filepath.Join(link, "other")},
	} {
		if fleet, err := pushedRoster(t.Context(), dirs, rosterOf{"acme", c.file}, c.dir, "HEAD", false); !fleet || err != nil {
			t.Errorf("%s: fleet %v, %v; want the fleet's roster, loaded", c.name, fleet, err)
		}
	}
}
