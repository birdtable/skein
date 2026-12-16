package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestAllocProfilesAreWrittenParseableAndFiveKept(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(isolate.TempDir(t), "profiles")
	at := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	for i := range 8 {
		if err := WriteAllocs(dir, at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := filepath.Glob(filepath.Join(dir, "allocs-*.pprof"))
	if err != nil || len(got) != ProfileKept {
		t.Fatalf("kept %v (%v), want %d, the newest", got, err, ProfileKept)
	}
	if want := "allocs-20261216-030003.000.pprof"; filepath.Base(got[0]) != want {
		t.Errorf("oldest kept is %s, want %s", filepath.Base(got[0]), want)
	}
	b, err := os.ReadFile(got[len(got)-1])
	if err != nil || len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		t.Errorf("the newest is not a gzipped profile: %v, %d bytes", err, len(b))
	}
}

func TestAWorkerWithNoProfileFolderWritesNothing(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	rounds := 0
	r := Profiled(func(string) func() { return func() { rounds++ } }, "", time.Now, func(err error) { t.Error(err) })
	r("a round")()
	if rounds != 1 {
		t.Fatalf("the round ran %d times", rounds)
	}
	if got, _ := os.ReadDir(dir); len(got) != 0 {
		t.Errorf("wrote %d files", len(got))
	}
	on := filepath.Join(dir, "p")
	Profiled(func(string) func() { return func() {} }, on, time.Now, func(err error) { t.Error(err) })("a round")()
	if got, _ := filepath.Glob(filepath.Join(on, "allocs-*.pprof")); len(got) != 1 {
		t.Errorf("with a folder, %d profiles written, want 1", len(got))
	}
}
