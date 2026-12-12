package warmed_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The hash reads each input's path, size and bytes in the roster's order,
// so two files that swap their contents, or the same files listed in
// another order, are another install; a missing input is named.
//
// What it costs when this fails: a worktree whose inputs changed reads
// current, and its stale install is held against a reinstall.
func TestTheHashIsTheInputsInOrder(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	for name, body := range map[string]string{"a.lock": "1", "b.lock": "2"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ab, err := warmed.Hash(root, []string{"a.lock", "b.lock"})
	if err != nil {
		t.Fatal(err)
	}
	if ba, _ := warmed.Hash(root, []string{"b.lock", "a.lock"}); ba == ab {
		t.Error("the inputs in another order hash the same")
	}
	_ = os.WriteFile(filepath.Join(root, "a.lock"), []byte("2"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "b.lock"), []byte("1"), 0o600)
	if swapped, _ := warmed.Hash(root, []string{"a.lock", "b.lock"}); swapped == ab {
		t.Error("two inputs that swapped their bytes hash the same")
	}
	if _, err := warmed.Hash(root, []string{"a.lock", "gone.lock"}); err == nil || !strings.Contains(err.Error(), "input gone.lock") {
		t.Errorf("a missing input: %v", err)
	}
}

// The hash takes the system and processor skein was built for, so a Mac's
// install and a Linux box's of the same inputs are two installs, and a test
// binary knows its own.
//
// What it costs when this fails: an install with native modules made on one
// system is cloned into a worktree on another, and its first require fails.
func TestTheHashTakesThePlatform(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	if err := os.WriteFile(filepath.Join(root, "deps.lock"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	mac, err := warmed.HashOn("darwin/arm64", root, []string{"deps.lock"})
	if err != nil {
		t.Fatal(err)
	}
	if linux, _ := warmed.HashOn("linux/amd64", root, []string{"deps.lock"}); linux == mac {
		t.Error("two platforms hash the same inputs the same")
	}
	if p := warmed.Platform(); strings.Count(p, "/") != 1 || p == "unknown" {
		t.Errorf("a test binary's platform is %q", p)
	}
	if here, _ := warmed.Hash(root, []string{"deps.lock"}); here == mac && warmed.Platform() != "darwin/arm64" {
		t.Error("Hash does not take this binary's platform")
	}
}

// SetAside moves the excluded paths a worktree holds out of the way of the
// step and back over whatever the step made there, leaves nothing beside the
// worktree, and skips a path the worktree does not hold.
//
// What it costs when this fails: an install empties node_modules and the
// linter's cache in node_modules/.cache goes with it, or the step's own
// cache replaces the worktree's.
func TestSetAsideKeepsTheWorktreesExcludedCache(t *testing.T) {
	t.Parallel()
	root := filepath.Join(isolate.TempDir(t), "wt")
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("node_modules/left-pad/index.js", "old")
	put("node_modules/.cache/lint/a", "mine")
	restore, err := warmed.SetAside(root, []string{"node_modules/.cache", "node_modules/.vite"})
	if err != nil {
		t.Fatal(err)
	}
	// the step: npm ci empties node_modules and writes a cache of its own
	if err := os.RemoveAll(filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	put("node_modules/left-pad/index.js", "new")
	put("node_modules/.cache/lint/a", "the step's")
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "node_modules/.cache/lint/a")); err != nil || string(b) != "mine" {
		t.Errorf("the worktree's cache reads %q, %v", b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "node_modules/left-pad/index.js")); string(b) != "new" {
		t.Errorf("the step's output reads %q", b)
	}
	if _, err := os.Lstat(filepath.Join(root, "node_modules/.vite")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an excluded path the worktree did not hold: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(root), "*warm-aside*")); len(left) != 0 {
		t.Errorf("the aside folder is left: %v", left)
	}
}
