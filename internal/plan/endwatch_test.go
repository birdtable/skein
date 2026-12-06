package plan

import (
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// holdWatchLock takes the lock at path as a watch does, with this
// process's pid written in it; releasing it lets the lock go. The caller
// owns it and releases it once, from one goroutine.
func holdWatchLock(t *testing.T, path string) *WatchLock {
	t.Helper()
	l, _, err := LockWatch(t.Context(), path, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// #3606: with launchd refusing every call, down ends the watch by its lock:
// a terminate to the pid the holder wrote, then the wait for the lock to go.
// The holder here is the test itself, which lets the lock go on the
// terminate as a watch ends on one. A lock nobody holds is no watch, and a
// holder that keeps it is an error.
//
// What it costs when this fails: on a host whose launchd answers error 141
// the watch can't be stopped, and keeps starting agents through a wrap.
func TestEndWatchEndsTheHolderByItsPid(t *testing.T) { //nolint:paralleltest // serial: it takes the process's SIGTERM with signal.Notify, and EndWatch terminates this process
	path := filepath.Join(t.TempDir(), "watch.lock")
	if _, held, err := EndWatch(path, time.Second); held || err != nil {
		t.Fatalf("no lock: %v %v", held, err)
	}
	f := holdWatchLock(t, path)
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM) //nolint:forbidigo // the test reads the terminate the watch is sent
	defer signal.Stop(term)
	// the goroutine owns the lock: it lets it go on the terminate, and the
	// test waits for it before it ends
	done := make(chan struct{})
	go func() { defer close(done); <-term; _ = f.Release() }()
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the holder never saw the terminate")
		}
	})
	w, held, err := EndWatch(path, 5*time.Second)
	if !held || err != nil || w.PID != os.Getpid() {
		t.Fatalf("a held lock: %+v %v %v", w, held, err)
	}
	if _, still, _ := PeekWatch(path); still {
		t.Error("the lock is still held after EndWatch")
	}

	// A holder that ignores the terminate keeps it: refused by name.
	stays := holdWatchLock(t, path)
	t.Cleanup(func() { _ = stays.Release() })
	if _, held, err := EndWatch(path, 100*time.Millisecond); !held || err == nil || !strings.Contains(err.Error(), "still holds") {
		t.Errorf("a holder that stays: %v %v", held, err)
	}
}
