package scratch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// tree writes files under dir, each path's parent folders made, at the
// size given.
func tree(t *testing.T, dir string, files map[string]int) {
	t.Helper()
	for p, n := range files {
		f := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A walk of a fixture folder gives its bytes, its files and its three
// largest top-level entries; a link, a loop back to the folder included, is
// unread and never followed, so nothing is counted twice; a folder it may
// not open is unread, never 0; and a walk past its limit is truncated, its
// totals at least what it read. A folder that is not there is empty.
//
// What it costs when this fails: doctor reports a scratch folder smaller or
// larger than it is, walks a link out of it or round a loop for ever, or a
// partial total reads as the whole.
func TestMeasure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tree(t, dir, map[string]int{
		"build/out.bin":       5000,
		"build/obj/a.o":       1000,
		"clone/README.md":     300,
		"clone/src/main.go":   700,
		"notes.txt":           40,
		"logs/2026-12-04.log": 2500,
	})
	if err := os.Symlink(dir, filepath.Join(dir, "loop")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir() // a folder beside the scratch, which a link must not reach
	tree(t, outside, map[string]int{"big.iso": 9000})
	if err := os.Symlink(outside, filepath.Join(dir, "build", "out")); err != nil {
		t.Fatal(err)
	}

	m, err := Measure(os.DirFS(dir), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := Size{
		Bytes: 9540, Files: 6,
		Largest: []Entry{{"build", 6000, 2}, {"logs", 2500, 1}, {"clone", 1000, 2}},
		Unread: []Unread{
			{"build/out", "a link, not followed"},
			{"loop", "a link, not followed"},
		},
	}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("the fixture:\n%+v\nwant\n%+v", m, want)
	}

	locked := filepath.Join(dir, "clone", "src")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Log("this user reads a folder of mode 0, so the unreadable folder is not tried")
	} else {
		m, err := Measure(os.DirFS(dir), 0)
		if err != nil {
			t.Fatal(err)
		}
		i := len(m.Unread) - 1
		if m.Files != 5 || m.Bytes != 8840 || len(m.Unread) != 3 || !containsPath(m.Unread, "clone/src") {
			t.Errorf("an unreadable folder: %d files, %d bytes, unread %+v, want 5, 8840 and the folder told unread", m.Files, m.Bytes, m.Unread[i])
		}
		if err := os.Chmod(locked, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	short, err := Measure(os.DirFS(dir), 4)
	if err != nil {
		t.Fatal(err)
	}
	if !short.Truncated || short.Files > 4 || short.Files == 0 {
		t.Errorf("a walk past 4 entries: %+v, want truncated with what it read", short)
	}

	none, err := Measure(os.DirFS(filepath.Join(dir, "gone")), 0)
	if err != nil || !reflect.DeepEqual(none, Size{}) {
		t.Errorf("a folder that is not there: %+v %v", none, err)
	}
}

func containsPath(us []Unread, p string) bool {
	for _, u := range us {
		if u.Path == p && !strings.Contains(u.Why, "link") {
			return true
		}
	}
	return false
}
