package warmed_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/clone/fake"
	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The hash reads each input's path, size and bytes in the roster's order,
// so two files that swap their contents, or the same files listed in
// another order, are another install; a missing input is named. A keep
// the disk can't clone leaves no warm install and no half made folder.
//
// What it costs when this fails: two worktrees with different inputs share
// one install, or a half kept install reads whole to the next worktree.
func TestTheHashIsTheInputsInOrderAndAKeepIsWholeOrNone(t *testing.T) {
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
	if err := os.Mkdir(filepath.Join(root, "vendor"), 0o750); err != nil {
		t.Fatal(err)
	}
	template := filepath.Join(isolate.TempDir(t), "acme--hq", ab)
	if err := warmed.Keep(t.Context(), &fake.Cloner{No: true}, root, template, ab, []string{"vendor"}); !errors.Is(err, spec.ErrNoClone) {
		t.Errorf("a keep with no clone: %v", err)
	}
	if left, _ := filepath.Glob(template + "*"); len(left) != 0 || warmed.Whole(template) {
		t.Errorf("a keep with no clone left %v", left)
	}
	if err := warmed.Keep(t.Context(), &fake.Cloner{}, root, template, ab, []string{"vendor"}); err != nil || !warmed.Whole(template) {
		t.Errorf("a keep: %v, whole %v", err, warmed.Whole(template))
	}
}

// Drop removes a repo's warm install that no record on the machine names
// and that is older than the cutoff, and keeps one a record names, a new
// one, and another repo's.
//
// What it costs when this fails: every hash a repo ever had keeps a whole
// install on disk, or an install a worktree still uses is removed.
func TestDropRemovesOnlyAnOldWarmInstallNoRecordNames(t *testing.T) {
	t.Parallel()
	state, root := isolate.TempDir(t), isolate.TempDir(t)
	if err := os.Mkdir(filepath.Join(root, "vendor"), 0o750); err != nil {
		t.Fatal(err)
	}
	keep := func(repo, hash string) string {
		t.Helper()
		dir := warmed.Template(state, repo, hash)
		if err := warmed.Keep(t.Context(), &fake.Cloner{}, root, dir, hash, []string{"vendor"}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	held, old, other := keep("acme/hq", "aaa"), keep("acme/hq", "bbb"), keep("acme/shop", "ccc")
	if err := warmed.Write(warmed.RecordFile(filepath.Join(state, "acme", "agents", "builder-2"), "acme/hq"), "aaa", time.Now(), root, []string{"vendor"}); err != nil {
		t.Fatal(err)
	}
	if n, err := warmed.Drop(state, "acme/hq", time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Errorf("a new unheld install was dropped: %d %v", n, err)
	}
	n, err := warmed.Drop(state, "acme/hq", time.Now().Add(time.Hour))
	if err != nil || n != 1 || warmed.Whole(old) || !warmed.Whole(held) || !warmed.Whole(other) {
		t.Errorf("drop: %d %v; old %v held %v other %v", n, err, warmed.Whole(old), warmed.Whole(held), warmed.Whole(other))
	}
}
