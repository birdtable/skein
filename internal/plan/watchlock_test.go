package plan

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A second watch of one project is refused with who holds it, and
// once the first lets go the next takes it.
func TestOneWatchHoldsAProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "watch.lock")
	now := time.Date(2026, 10, 21, 3, 0, 0, 0, time.UTC)
	first, me, err := LockWatch(t.Context(), path, now)
	if err != nil || me.PID != os.Getpid() {
		t.Fatalf("first: %v %+v", err, me)
	}
	second, held, err := LockWatch(t.Context(), path, now.Add(time.Minute))
	if !errors.Is(err, ErrWatched) || second != nil || held.PID != os.Getpid() || !held.Since.Equal(now) {
		t.Fatalf("second: %v %+v", err, held)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	third, _, err := LockWatch(t.Context(), path, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("after the first let go: %v", err)
	}
	_ = third.Release()
}

// A watch's lock carries the binary, build and launchd it was
// started with, which the next holder's refusal and doctor read back.
func TestAWatchsLockSaysWhichSkeinItRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "watch.lock")
	now := time.Date(2026, 10, 29, 3, 0, 0, 0, time.UTC)
	as := Watching{Binary: "/usr/local/bin/skein", Build: "v0.1.6 (ef91c6e)", Service: true}
	first, me, err := LockWatchAs(t.Context(), path, now, as)
	if err != nil || me.Binary != as.Binary || me.PID != os.Getpid() {
		t.Fatalf("first: %v %+v", err, me)
	}
	defer first.Release() //nolint:errcheck // the test's own lock
	_, held, err := LockWatch(t.Context(), path, now)
	if !errors.Is(err, ErrWatched) || held.Binary != as.Binary || held.Build != as.Build || !held.Service || !held.Since.Equal(now) {
		t.Errorf("read back: %v %+v", err, held)
	}
}

// A peek reads the watch's lock and writes nothing: a free lock's
// file stays byte for byte, a held one reads as its holder, and a missing
// one is not made.
//
// What it costs when this fails: status, which peeks every run, rewrites
// the lock with its own pid, and a watch starting then is refused as
// running already.
func TestAPeekReadsTheWatchAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "acme", "watch.lock")
	if _, held, err := PeekWatch(path); err != nil || held {
		t.Fatalf("missing: %v %v", held, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a peek made the file: %v", err)
	}
	now := time.Date(2026, 10, 29, 3, 0, 0, 0, time.UTC)
	held, _, err := LockWatchAs(t.Context(), path, now, Watching{Binary: "/usr/local/bin/skein", Build: "v0.1.6 (ef91c6e)"})
	if err != nil {
		t.Fatal(err)
	}
	w, ok, err := PeekWatch(path)
	if err != nil || !ok || w.Binary != "/usr/local/bin/skein" || w.PID != os.Getpid() {
		t.Errorf("held: %v %v %+v", ok, err, w)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path) //nolint:gosec // the test's own lock
	if _, ok, err := PeekWatch(path); err != nil || ok {
		t.Errorf("free: %v %v", ok, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) { //nolint:gosec // the test's own lock
		t.Errorf("a peek of a free lock wrote it:\n%s\nwas\n%s", after, before)
	}
}

// A watch that starts while peeks run one after another takes the
// lock within its wait, never refused as running: a peek holds the lock
// shared for a moment, and the watch's wait rides over each.
//
// What it costs when this fails: a watch started while status runs in a
// loop (a view open, a lead polling) ends busy, "the watch runs already",
// and launchd starts it again and again.
func TestAWatchRidesOverAPeek(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "watch.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	peeks := make(chan int)
	firstPeek := make(chan struct{})
	go func() {
		n := 0
		for !stop.Load() {
			if _, _, err := PeekWatch(path); err == nil {
				if n++; n == 1 {
					close(firstPeek)
				}
			}
		}
		peeks <- n
	}()
	<-firstPeek
	held, _, err := LockWatch(t.Context(), path, time.Now())
	stop.Store(true)
	n := <-peeks
	if err != nil {
		t.Fatalf("a watch behind %d peeks: %v", n, err)
	}
	_ = held.Release()
	if n == 0 {
		t.Error("no peek ran beside the watch, so the test proved nothing")
	}
}

// A probe of a watch another holder has says it runs, with what
// its note says; once that holder is gone, as a killed one is, with its
// note left where it wrote it, the watch reads as not running. flock(2)
// holds per open file, so this process's own lock stands for another
// process's, and a release with its note put back for a kill: the kernel
// drops a dead process's lock as Release drops it, and leaves its note.
//
// What it costs when this fails: status and doctor say a killed watch
// runs, by the note it left, and nobody starts another.
func TestAWatchsNoteOutlivesItButNotItsHold(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "acme", "watch.lock")
	held, _, err := LockWatchAs(t.Context(), path, time.Now(), Watching{Binary: "/usr/local/bin/skein"})
	if err != nil {
		t.Fatal(err)
	}
	w, ok, err := PeekWatch(path)
	if err != nil || !ok || w.PID != os.Getpid() || w.Binary != "/usr/local/bin/skein" {
		t.Fatalf("held: %v %v %+v", ok, err, w)
	}
	note, err := os.ReadFile(NotePath(path))
	if err != nil {
		t.Fatalf("the watch's note: %v", err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(NotePath(path), note, 0o600); err != nil {
		t.Fatal(err)
	}
	if w, ok, err := PeekWatch(path); err != nil || ok {
		t.Errorf("a gone watch with its note left: %v %v %+v", ok, err, w)
	}
	again, _, err := LockWatch(t.Context(), path, time.Now())
	if err != nil {
		t.Fatalf("a watch after the gone one: %v", err)
	}
	_ = again.Release()
}

// A round lock another holds is given up on once the wait
// asked is over, never waited out, naming the holder its note names; once
// it is let go, the next take has it.
func TestARoundLockIsWaitedForOnlySoLong(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme", "round.lock")
	held, err := LockRound(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	l, by, ok, err := LockRoundWithin(t.Context(), path, 300*time.Millisecond)
	if ok || l != nil || err != nil {
		t.Fatalf("a held lock: %v %v %v", l, ok, err)
	}
	if by.PID != os.Getpid() || !strings.Contains(by.Command, "plan.test") {
		t.Errorf("the holder: %+v, want pid %d and its command", by, os.Getpid())
	}
	if _, _, ok, _ := TryRound(t.Context(), path); ok {
		t.Error("TryRound took a held lock")
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	l, _, ok, err = LockRoundWithin(t.Context(), path, 0)
	if !ok || err != nil {
		t.Fatalf("a free lock: %v %v", ok, err)
	}
	_ = l.Release()
}

// The holder of a round lock is said as a person reads it, and its
// command never carries a note's text or a file's path.
func TestARoundsHolderIsSaidWithoutItsArguments(t *testing.T) {
	t.Parallel()
	if got := commandWords([]string{"/usr/local/bin/skein", "send", "builder", "the v1 sha is abc", "--apply", "--body-file=/tmp/x"}); got != "skein send builder --apply --body-file" {
		t.Errorf("command words: %q", got)
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	r := Rounding{PID: 38093, Since: now.Add(-90 * time.Second), Command: "skein up --apply --watch"}
	if got := r.Words(now); got != "skein up --apply --watch, pid 38093, for 1m30s" {
		t.Errorf("words: %q", got)
	}
	if got := (Rounding{}).Words(now); got != "another command" {
		t.Errorf("no note: %q", got)
	}
}
