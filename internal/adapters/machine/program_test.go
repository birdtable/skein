package machine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A program's file put in its place by another, as an install does, or
// written again, is said; the same file, or none there in the moment
// between an install's remove and its write, is not. The file a program
// started from is held open as the running program holds it, so its
// inode is not freed for the new file to take, as Linux would otherwise.
//
// What it costs when this fails: after an upgrade, the Engine and its
// workers run the old build until the machine restarts; or an Engine that
// was not upgraded ends again and again.
func TestAProgramSaysWhenItsFileChanged(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "skein")
	write := func(body string) {
		t.Helper()
		tmp := filepath.Join(dir, "skein.new")
		if err := os.WriteFile(tmp, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	write("v1")
	p, err := Running(path)
	if err != nil {
		t.Fatal(err)
	}
	running, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = running.Close() })
	if why := p.Changed(); why != "" {
		t.Errorf("the file it started from: %q, want none", why)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if why := p.Changed(); why != "" {
		t.Errorf("no file there: %q, want none", why)
	}
	write("v1")
	if why := p.Changed(); !strings.Contains(why, "was replaced") {
		t.Errorf("another file in its place: %q, want it said replaced", why)
	}

	write("v1")
	q, _ := Running(path)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if why := q.Changed(); !strings.Contains(why, "written again") {
		t.Errorf("the file written again: %q, want it said", why)
	}
	if why := (Started{}).Changed(); why != "" {
		t.Errorf("a program never read: %q, want none", why)
	}
}
