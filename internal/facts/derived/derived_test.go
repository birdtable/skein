package derived

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A measure is kept in the fleet's folder of skein's cache, read back whole,
// and one never kept, dropped or lost with the cache folder reads as not
// there, which its reader says as not read (R5), never as a zero.
//
// What it costs when this fails: a measure the next pass makes again sits
// beside the databases as a second truth, or a lost one reads as nothing.
func TestAMeasureIsKeptInTheCacheAndALostOneIsNotThere(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	type weight struct{ Bytes int64 }
	var got weight
	if err := Read(d, "acme", "w.json", &got); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a measure never kept read as %v, %v, want fs.ErrNotExist", got, err)
	}
	if err := Keep(d, "acme", "w.json", weight{Bytes: 4096}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.Cache, "acme", "w.json")); err != nil {
		t.Errorf("the measure is not in the fleet's cache folder: %v", err)
	}
	if entries, _ := os.ReadDir(d.State); len(entries) != 0 {
		t.Errorf("the state folder holds %v, want nothing of a measure", entries)
	}
	if err := Read(d, "acme", "w.json", &got); err != nil || got.Bytes != 4096 {
		t.Errorf("read %v, %v, want 4096 bytes", got, err)
	}
	if err := Drop(d, "acme", "w.json"); err != nil {
		t.Fatal(err)
	}
	if err := Read(d, "acme", "w.json", &got); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a dropped measure read as %v, want fs.ErrNotExist", err)
	}
	if err := Keep(paths.Dirs{State: d.State}, "acme", "w.json", got); !errors.Is(err, ErrNoCache) {
		t.Errorf("with no cache folder Keep said %v, want ErrNoCache", err)
	}
	if err := Keep(d, "../acme", "w.json", got); err == nil {
		t.Error("a fleet that is no name was kept")
	}
}
