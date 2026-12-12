package jobs

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A detached run's record keeps what its start wrote, its exit once it
// ends, and the tail of its log, and reads an id that is not one it made as
// no run, never as a path.
//
// What it costs when this fails: a gate that ran 15 minutes has no verdict
// to read, so it runs again, or an id reads a file outside the run folder.
func TestADetachedRunKeepsItsVerdict(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Now()
	id, err := NewDetached(d, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteDetached(d, Detached{ID: id, Job: "heavy-test", Command: "make test", PID: 1, Started: now}); err != nil {
		t.Fatal(err)
	}
	if r, end, err := ReadDetached(d, id); err != nil || end != nil || r.Job != "heavy-test" {
		t.Fatalf("a run that has not ended: %+v %v %v", r, end, err)
	}
	if err := WriteDetachedEnd(d, id, DetachedEnd{Code: 3, Ended: now}); err != nil {
		t.Fatal(err)
	}
	if _, end, err := ReadDetached(d, id); err != nil || end == nil || end.Code != 3 {
		t.Fatalf("a run that ended: %+v %v", end, err)
	}
	log, _ := DetachedLog(d, id)
	if err := os.WriteFile(log, []byte("a\nb\nc\nd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := LogTail(d, id, 2); err != nil || got != "c\nd" {
		t.Errorf("tail = %q, %v", got, err)
	}
	for _, bad := range []string{"../x", "", id + "/../..", strings.ToLower(id)} {
		if _, _, err := ReadDetached(d, bad); !errors.Is(err, ErrNoDetached) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, _, err := ReadDetached(d, "20200101T000000Z-00000000"); !errors.Is(err, ErrNoDetached) {
		t.Errorf("an id with no folder: %v", err)
	}
}

// A run's folder is forgotten a week after it began, and a newer one stays.
//
// What it costs when this fails: the state folder keeps every run's log for good.
func TestDetachedRunsOlderThanAWeekAreForgotten(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Now()
	old, err := NewDetached(d, now.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := DetachedFolder(d, old)
	if err := os.Chtimes(f, now.Add(-30*24*time.Hour), now.Add(-30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewDetached(d, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f); err == nil {
		t.Errorf("the old run %s was kept", old)
	}
	if g, _ := DetachedFolder(d, fresh); g == "" {
		t.Fatal("no folder")
	} else if _, err := os.Stat(g); err != nil {
		t.Errorf("the new run was not kept: %v", err)
	}
}
