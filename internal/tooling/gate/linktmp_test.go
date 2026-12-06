package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Two linked-tmp runs at once on one machine each get a folder of their own
// under gate/linked, and neither's start or end removes the other's files: on
// 6 Dec a run's linktmp removed the whole folder while another's tests were
// writing in it, and 23 of their tests failed. A run's end removes its own
// folder whole, one a test left mode 000 among it, and refuses any path that
// is not a run's link under the root, removing nothing.
//
// What it costs when this fails: a linked-tmp run beside a proof turns the
// proof red, or the folder fills with every run's leftovers.
func TestTwoLinkedRunsAtOnceKeepEachOthersFiles(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "gate", "linked")
	sibling := filepath.Join(root, "real") // the old layout's folder, which no run reads or removes
	if err := os.MkdirAll(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := func(link, name string) string {
		p := filepath.Join(link, name) // written through the link, as a test's TempDir is
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	held := func(p string) {
		t.Helper()
		if _, err := os.Stat(p); err != nil {
			t.Errorf("another run removed %s: %v", p, err)
		}
	}
	// one run starts and writes, a second starts beside it, writes, and ends
	a, err := linkIn(root)
	if err != nil {
		t.Fatal(err)
	}
	aFile := marker(a, "a")
	b, err := linkIn(root)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("two runs were given one link, %s", a)
	}
	marker(b, "b")
	held(aFile)
	if err := linkDone(root, b); err != nil {
		t.Fatal(err)
	}
	held(aFile)
	held(sibling)
	if _, err := os.Lstat(filepath.Dir(b)); !os.IsNotExist(err) {
		t.Errorf("the second run's folder is still there after its end: %v", err)
	}
	// the first ends with a folder a test left mode 000 inside it, which goes too
	locked := filepath.Join(a, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	marker(locked, "inside")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	if err := linkDone(root, a); err != nil {
		t.Errorf("the first run's end: %v", err)
	}
	if _, err := os.Lstat(filepath.Dir(a)); !os.IsNotExist(err) {
		t.Errorf("the first run's folder is still there after its end: %v", err)
	}
	held(sibling)
	// many at once, each holding its own file to its end
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			l, err := linkIn(root)
			if err != nil {
				t.Error(err)
				return
			}
			p := filepath.Join(l, "mine")
			if err := os.WriteFile(p, []byte("mine"), 0o600); err != nil {
				t.Error(err)
				return
			}
			if _, err := os.Stat(p); err != nil {
				t.Errorf("a run beside it removed %s: %v", p, err)
			}
			if err := linkDone(root, l); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	// a path that is not a run's link is refused, and nothing is removed
	for _, bad := range []string{sibling, root, filepath.Join(sibling, "link"), filepath.Join(root, "run-x", "real")} {
		if err := linkDone(root, bad); err == nil {
			t.Errorf("linkDone(%s) removed what is not a run's folder", bad)
		}
	}
	held(sibling)
}
