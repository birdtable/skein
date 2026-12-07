package plan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
