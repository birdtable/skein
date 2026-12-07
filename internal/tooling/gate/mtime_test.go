package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The two release builds pack the same files at the same time: gate mtime
// sets a file, and each file under a folder, to the commit's time, and passes
// over a path that is not there. The plant: a time that is not a number.
//
// What it costs when this fails: the build's and the rebuild's .rpm differ by
// the time each checked out LICENSE or downloaded skein-engine, and the
// release never publishes.
func TestMtimeSetsEachFileToTheCommitsTime(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	licence := write(t, dir, "LICENSE", "the licence\n")
	engine := write(t, dir, "engine/linux_amd64/skein-engine", "an engine\n")
	var out, errs bytes.Buffer
	if code := mtime("1765000000", []string{licence, filepath.Join(dir, "engine"), filepath.Join(dir, "absent")}, &lines{w: &out}, &lines{w: &errs}); code != 0 {
		t.Fatalf("mtime: exit %d\n%s", code, errs.String())
	}
	for _, f := range []string{licence, engine} {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if !st.ModTime().Equal(time.Unix(1765000000, 0)) {
			t.Errorf("%s is at %s, want the commit's time", f, st.ModTime().UTC())
		}
	}
	if !strings.Contains(out.String(), "2 files") {
		t.Errorf("the count: %s", out.String())
	}
	if code := mtime("yesterday", []string{licence}, &lines{w: &out}, &lines{w: &errs}); code != 2 {
		t.Errorf("a time that is not a number: exit %d, want 2", code)
	}
}
