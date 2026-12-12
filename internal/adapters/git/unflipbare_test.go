package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// UnflipBare sets core.bare back to false and touches nothing else of the
// clone's config, and never while another git holds config.lock: it tries
// once, says ErrLocked, and leaves the lock.
//
// What it costs when this fails: a flipped clone stays bare and blocks every
// lane's push, or the repair writes over a config another git is writing.
func TestUnflipBareSetsOneKeyAndYieldsToAHeldLock(t *testing.T) {
	root := isolate.TempDir(t)
	clone := filepath.Join(root, "fleet")
	gitIn(t, root, "init", "-q", "-b", "main", clone)
	gitIn(t, clone, "config", "user.name", "kept")
	gitIn(t, clone, "config", "core.bare", "true")
	lock := filepath.Join(clone, ".git", "config.lock")
	if err := os.WriteFile(lock, []byte("another git's"), 0o600); err != nil {
		t.Fatal(err)
	}
	held, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := (Writer{}).UnflipBare(held, clone, lock); !errors.Is(err, workspace.ErrLocked) || !strings.Contains(err.Error(), "another git holds "+lock) {
		t.Errorf("a held lock: %v", err)
	}
	if b, err := os.ReadFile(lock); err != nil || string(b) != "another git's" { //nolint:gosec // the test's own lock
		t.Errorf("the lock was touched: %q %v", b, err)
	}
	if got := gitIn(t, clone, "config", "--local", "core.bare"); got != "true" {
		t.Errorf("core.bare under a held lock: %s", got)
	}
	_ = os.Remove(lock)
	if err := (Writer{}).UnflipBare(context.Background(), clone, lock); err != nil {
		t.Fatalf("once the lock went: %v", err)
	}
	if got := gitIn(t, clone, "config", "--local", "core.bare"); got != "false" {
		t.Errorf("core.bare after the repair: %s", got)
	}
	if got := gitIn(t, clone, "config", "--local", "user.name"); got != "kept" {
		t.Errorf("another key of the config changed: %s", got)
	}
}
