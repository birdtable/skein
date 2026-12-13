package prune

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What it costs when this fails: a person sees a full disk, and doctor does
// not say which folder fills it, though machine.toml's [disk] watch names it.
func TestDoctorSizesEachFolderTheWatchKeyLists(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	planted, absent := filepath.Join(root, "planted"), filepath.Join(root, "absent")
	if err := os.MkdirAll(planted, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(planted, "a"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := append([]string{"free: 1 GiB"}, WatchLines([]string{planted, absent, "relative"})...)
	want := []string{
		"free: 1 GiB",
		"watch " + planted + ": at " + planted + ", " + shared,
		"watch " + absent + ": none at " + absent,
		"watch relative: not read: no folder is known for it",
	}
	if len(got) != len(want) {
		t.Fatalf("lines %q", got)
	}
	for i, w := range want {
		head, tail, _ := strings.Cut(w, ": ")
		if !strings.HasPrefix(got[i], head+": ") || !strings.Contains(got[i], tail) {
			t.Errorf("line %d is %q, want it to start %q and hold %q", i, got[i], head, tail)
		}
	}
	if cut := cacheSize(root, 1); !strings.HasPrefix(cut, "at least ") {
		t.Errorf("a cut walk says %q", cut)
	}
}

// With no key, doctor names no cache: skein holds no tool's list.
func TestDoctorNamesNoFolderWithoutTheWatchKey(t *testing.T) {
	t.Parallel()
	got := WatchLines(nil)
	if len(got) != 0 {
		t.Fatalf("lines %q", got)
	}
}
