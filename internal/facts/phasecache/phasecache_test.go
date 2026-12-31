package phasecache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readAt is when each test here reads the phase first.
func readAt() time.Time { return time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC) }

// A phase cache file that has not moved is read once, and one rewritten is
// read again.
//
// What it costs when this fails: either every tool call of every agent reads
// and parses phase.json again, or a changed phase is not seen.
func TestAPhaseCacheFileIsReadOnceUntilItMoves(t *testing.T) {
	t.Parallel()
	now := readAt()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	path, err := Path(dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string, size int) {
		t.Helper()
		if err := Write(path, Kept{At: now, Body: []byte(body + strings.Repeat(" ", size))}); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	put(`{"phase":"paused"}`, 0)
	// A hit hands back the body kept for this path, the same bytes each time;
	// a miss reads and parses the file again, a body of its own. Counting
	// the distinct bodies is per path: caches.Counts() is the package's, and
	// a parallel test's reads move it.
	bodies := map[*byte]bool{}
	for range 5 {
		c, ok := Read(path)
		if !ok || !strings.Contains(string(c.Body), "paused") {
			t.Fatalf("read %q, %v; want paused", c.Body, ok)
		}
		bodies[&c.Body[0]] = true
	}
	if len(bodies) != 1 {
		t.Errorf("five reads of an unmoved file gave %d bodies; want one, read once", len(bodies))
	}
	put(`{"phase":"building"}`, 7)
	if c, ok := Read(path); !ok || !strings.Contains(string(c.Body), "building") {
		t.Errorf("after a rewrite read %q, %v; want building", c.Body, ok)
	}
}

// What is read back is what was written, with its time; a file that is
// missing, cut short or has no time keeps nothing; and a write leaves the
// cache's folder holding its one file.
//
// What it costs when this fails: a write that was interrupted is judged as a
// phase, or every fetch leaves a file behind in the project's folder.
func TestOnlyAWholeWriteIsKept(t *testing.T) {
	t.Parallel()
	now := readAt()
	path, err := Path(paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := Read(path); ok {
		t.Error("a file that is not there was read")
	}
	for range 2 {
		if err := Write(path, Kept{At: now, Body: []byte(`{"phase":"paused"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if c, ok := Read(path); !ok || !c.At.Equal(now) || string(c.Body) != `{"phase":"paused"}` {
		t.Errorf("read back %q at %v, %v", c.Body, c.At, ok)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Errorf("the folder holds %v (%v), want phase.json alone", files, err)
	}
	for name, body := range map[string]string{"cut short": `{"at":"2026-10-21T08:00:00Z","bo`, "no time": `{"body":{"phase":"paused"}}`} {
		p := filepath.Join(isolate.TempDir(t), "phase.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if c, ok := Read(p); ok {
			t.Errorf("%s: kept %+v", name, c)
		}
	}
}

// A write never changes the file a reader has: the new read takes its place
// whole, so a write cut short leaves the last one as it was.
//
// What it costs when this fails: a reader beside a write meets half a file,
// and a guard has no phase to go by.
func TestAWriteTakesTheOldFilesPlaceWhole(t *testing.T) {
	t.Parallel()
	now := readAt()
	path, err := Path(paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(path, Kept{At: now, Body: []byte(`{"phase":"paused"}`)}); err != nil {
		t.Fatal(err)
	}
	was, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(filepath.Dir(path), "held") // the same file by another name, as a reader's open handle is
	if err := os.Link(path, held); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, Kept{At: now, Body: []byte(`{"phase":"building"}`)}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(held); err != nil || string(b) != string(was) {
		t.Errorf("the file a reader held is now %q, %v; want it as it was, %q", b, err, was)
	}
}

// A cache file removed while it is read is not kept: the next read finds it
// gone.
//
// What it costs when this fails: a phase nobody keeps any more is judged for
// as long as its file stays away.
func TestAPhaseFileRemovedAsItIsReadIsNotKept(t *testing.T) { //nolint:paralleltest // serial: it swaps readFile
	path, err := Path(paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(path, Kept{At: readAt(), Body: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	was := readFile
	t.Cleanup(func() { readFile = was })
	readFile = func(p string) ([]byte, error) {
		b, err := was(p)
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return b, err
	}
	if _, ok := Read(path); !ok {
		t.Fatal("the file that was there for the read did not read")
	}
	readFile = was
	if _, ok := Read(path); ok {
		t.Error("the removed file's phase is still handed out")
	}
}
