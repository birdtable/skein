package filenotice

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A file put into a watched folder is told, a burst of them as one or two,
// and so is a watched file with another put in its place, as an install does
// it. A path not there is refused as not there.
//
// What it costs when this fails: an event a hook kept while the Engine was
// slow waits a minute to be read, or the Engine runs its old build for a
// minute after an upgrade.
func TestAFileThatMovesIsTold(t *testing.T) {
	t.Parallel()
	dir, bin := isolate.TempDir(t), isolate.TempDir(t)
	program := filepath.Join(bin, "skein")
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(path), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(program)
	n, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, program, dir} {
		if err := n.Watch(p); err != nil {
			t.Fatal(err)
		}
	}
	told := func(what string) {
		t.Helper()
		select {
		case <-n.Moved():
		case <-time.After(20 * time.Second):
			t.Fatalf("%s was not told in 20 s", what)
		}
		for quiet := false; !quiet; { // what the same move still tells
			select {
			case <-n.Moved():
			case <-time.After(200 * time.Millisecond):
				quiet = true
			}
		}
	}
	for _, name := range []string{"a", "b", "c"} {
		write(filepath.Join(dir, name))
	}
	told("a file put into a folder")
	write(program + ".new")
	if err := os.Rename(program+".new", program); err != nil {
		t.Fatal(err)
	}
	told("a file put in another's place")
	if err := n.Watch(filepath.Join(dir, "never")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a path not there: %v, want not there", err)
	}
}
