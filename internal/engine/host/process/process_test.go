package process

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// Run opens the door, says where it listens, and returns nil once its
// context ends, the socket gone; a folder it may not listen in is its
// refusal, before it says it listens.
//
// What it costs when this fails: the engine reports a start it never
// made, or a stop leaves its socket behind for the next start to trip on.
func TestRunListensThenStopsCleanly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	heard := make(chan string, 1)
	done := make(chan error, 1)
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	go func() { done <- Run(ctx, Config{Folder: folder, Listening: func(addr string) { heard <- addr }}) }()

	var addr string
	select {
	case addr = <-heard:
	case err := <-done:
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
		}
		t.Fatalf("Run returned before it listened: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not listen within 10 s")
	}
	if _, err := os.Lstat(addr); err != nil {
		t.Fatalf("no socket at %s: %v", addr, err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the stop: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop within 10 s of its context ending")
	}
	if _, err := os.Lstat(addr); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}

	told := false
	if err := Run(t.Context(), Config{Folder: "relative", Listening: func(string) { told = true }}); err == nil || told {
		t.Errorf("a relative folder: %v, told it listens: %v", err, told)
	}
}
