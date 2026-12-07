package read_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// The view's sweep names each transcript it listed by the device and inode
// the file has, so the record keeps every file still there and retires
// only the ones gone.
//
// What it costs when this fails: every listed transcript is retired from
// its fleet's record at each answer and read again from its start.
func TestTheSweepNamesEachListedTranscriptByItsDeviceAndInode(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	var mu sync.Mutex
	seen := map[[2]uint64]bool{}
	cfg.Sweep = func(ids []fact.FileID, _ []string) {
		mu.Lock()
		defer mu.Unlock()
		for _, id := range ids {
			seen[[2]uint64{id.Dev, id.Ino}] = true
		}
	}
	r := read.New(cfg)
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	r.Close()
	f, err := os.Open(filepath.Join(cfg.ClaudeDir, "projects", "-acme-home-agents-hub", "11111111-1111-4111-8111-111111111111.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	k, err := fileid.Of(f)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !seen[[2]uint64{k.Dev, k.Ino}] {
		t.Errorf("the sweep named %d files, not hub's transcript (%d, %d)", len(seen), k.Dev, k.Ino)
	}
}
