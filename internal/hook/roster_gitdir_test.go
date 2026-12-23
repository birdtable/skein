package hook

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The roster check reads the repo git is told by GIT_DIR or --git-dir, a
// relative one from the folder the command runs in, with or without
// GIT_WORK_TREE.
//
// What it costs when this fails: a roster that does not load reaches the
// default branch of its repo unjudged.
func TestTheRosterIsReadInTheRepoGitIsTold(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	root := isolate.TempDir(t)
	home, fleet, shop := filepath.Join(root, "home"), filepath.Join(root, "fleet"), filepath.Join(root, "shop")
	if err := os.CopyFS(home, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	gittest.Init(t, home)
	gittest.Commit(t, home, "good")
	gittest.Clone(t, home, fleet, 0)
	gittest.Clone(t, home, shop, 0)
	for d, url := range map[string]string{home: "https://example.com/acme/hq.git", fleet: "https://example.com/acme/hq.git", shop: "https://example.com/acme/shop.git"} {
		gittest.SetConfig(t, d, "remote.origin.url", url)
	}
	if err := os.WriteFile(filepath.Join(fleet, "skein.toml"), []byte("not a roster ["), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Commit(t, fleet, "bad")
	x.d.PushedRoster = func(ctx context.Context, project, dir, src string, commits bool) (bool, error) {
		return pushedRoster(ctx, x.d.Dirs, rosterOf{project, filepath.Join(home, "skein.toml")}, dir, src, commits)
	}

	f, s := filepath.ToSlash(fleet), filepath.ToSlash(shop)
	for _, c := range []struct {
		line    string
		refused bool
	}{
		{"GIT_DIR=" + f + "/.git git push origin HEAD:main", true},
		{"GIT_DIR=" + f + "/.git GIT_WORK_TREE=" + f + " git push origin HEAD:main", true},
		{"cd " + s + " && GIT_DIR=../fleet/.git git push origin HEAD:main", true},
		{"git -C " + s + " --git-dir=../fleet/.git push origin HEAD:main", true},
		{"git --git-dir " + f + "/.git push origin HEAD:main", true},
		{"export GIT_DIR=" + f + "/.git && git -C " + s + " push origin HEAD:main", true},
		{"GIT_WORK_TREE=" + s + " git -C " + f + " push origin HEAD:main", true},
		{"GIT_DIR=" + s + "/.git git -C " + f + " push origin HEAD:main", false},
		{"GIT_DIR=" + s + "/.git make; git -C " + f + " push origin HEAD:main", true},
		{"set -P; cd " + f + " && git push origin HEAD:main", true},
		{"set -P; cd " + s + " && git push origin HEAD:main", false},
		{"export CDPATH=x; cd " + f + " && git push origin HEAD:main", true},
		{"export CDPATH=x; cd " + s + " && git push origin HEAD:main", false},
		{"unset CDPATH; cd " + f + " && git push origin HEAD:main", true},
		{"unset CDPATH; cd " + s + " && git push origin HEAD:main", false},
		{"export CDPATH=x; cd " + f + "/../fleet && git push origin HEAD:main", true},
		{"cd " + f + " && export CDPATH=x && cd . && git push origin HEAD:main", true},
		{"cd " + s + " && export CDPATH=x && cd ../fleet && git push origin HEAD:main", true},
	} {
		x.run("PreToolUse", GuardGate, bash(c.line))
		if r := denied(t, x); strings.Contains(r, "a roster that does not load") != c.refused {
			t.Errorf("%q: %q, want the roster refused %v", c.line, r, c.refused)
		}
	}
}
