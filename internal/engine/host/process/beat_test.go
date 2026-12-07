package process

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A running engine has written when it was up, and its stop writes the time
// it stopped.
//
// What it costs when this fails: status says a stopped engine was never up,
// or names the wrong time.
func TestRunSaysWhenItWasLastUp(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	var minutes atomic.Int64
	start := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	done, _, stop := running(t, Config{Folder: folder, Now: func() time.Time { return start.Add(time.Duration(minutes.Load()) * time.Minute) }})
	last := func() string {
		b, err := os.ReadFile(filepath.Join(folder, spec.EngineBeatFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := last(); got != "2026-12-07T01:00:00Z\n" {
		t.Errorf("while it runs: %q", got)
	}
	minutes.Store(5)
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := last(); got != "2026-12-07T01:05:00Z\n" {
		t.Errorf("after its stop: %q", got)
	}
}
