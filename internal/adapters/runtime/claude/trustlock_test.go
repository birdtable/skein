package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The home trusted the folder that holds
// the roster's clone, skein read the clone as trusted from it and wrote
// nothing, and Claude, which takes no trust from above a repository's root,
// asked "Adding a new directory" at every fresh start. TrustAdded writes the
// clone's own key.
//
// What it costs when this fails: every agent of a fleet stops at the prompt
// on every fresh start, the hub too, with nobody to answer it.
func TestTrustAddedTrustsARepositoryUnderATrustedFolder(t *testing.T) {
	ctx := context.Background()
	repo, _ := tempRepo(t)
	root, err := gitread.DefaultBranch{}.Root(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := homeWith(t, `{"projects":{"`+ProjectKey(filepath.Dir(root))+`":{"hasTrustDialogAccepted":true}}}`)
	c := &Claude{Homes: []Home{h}, Git: gitread.DefaultBranch{}}
	if got := UntrustedAdded(ctx, c.Git, c.Homes, repo); got != root {
		t.Errorf("UntrustedAdded under a trusted folder: %q, want %q", got, root)
	}
	if key, err := c.TrustAdded(ctx, "work", repo); key != root || err != nil {
		t.Fatalf("TrustAdded under a trusted folder: %q, %v, want %q", key, err, root)
	}
	b, _ := os.ReadFile(filepath.Join(h.Dir, ".claude.json")) //nolint:errcheck // the test's own file
	if v, err := ParseTrusted(b, root, root); v != spec.Yes || err != nil {
		t.Errorf("the clone's own key is not set: %v %v\n%s", v, err, b)
	}
}

// skein wrote a folder's key and Claude asked
// anyway, the key gone from the file. Claude saves .claude.json by reading it
// under <file>.lock and writing back what it read, so skein's rename inside
// that hold is lost. Trust takes the same lock: it waits out a live holder
// and writes onto what the holder wrote, takes over a holder dead past
// LockStale, refuses by name after lockWait, and leaves no lock behind.
//
// What it costs when this fails: the trust skein logs as written is gone by
// the time Claude reads it, and the agent waits at the prompt for a person.
func TestTrustTakesClaudesLockOnTheFile(t *testing.T) {
	wait, poll := lockWait, lockPoll
	t.Cleanup(func() { lockWait, lockPoll = wait, poll })
	lockPoll = 2 * time.Millisecond

	// A live save: Claude holds the lock, has read the file, and writes its
	// change back after skein has started.
	h, path := homeWith(t, `{"projects":{}}`)
	lock := path + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Trust(h, "/a") }()
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(path, []byte(`{"projects":{"/claude":{"hasTrustDialogAccepted":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if trusted(t, h, "/a") != spec.Yes || trusted(t, h, "/claude") != spec.Yes {
		b, _ := os.ReadFile(path) //nolint:errcheck // the test's own file
		t.Errorf("skein's key or Claude's save is lost:\n%s", b)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("the lock is left behind: %v", err)
	}

	// A dead holder's lock is taken over.
	h, path = homeWith(t, `{"projects":{}}`)
	lock = path + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-LockStale - time.Second)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if err := Trust(h, "/a"); err != nil || trusted(t, h, "/a") != spec.Yes {
		t.Errorf("a stale lock: %v", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("the taken-over lock is left behind: %v", err)
	}

	// A live holder that keeps it is refused by name, and nothing changes.
	lockWait = 30 * time.Millisecond
	h, path = homeWith(t, `{"projects":{}}`)
	lock = path + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	err := Trust(h, "/a")
	if err == nil || !strings.Contains(err.Error(), lock) || !strings.Contains(err.Error(), "trusted /a") {
		t.Errorf("a held lock: %v", err)
	}
	if trusted(t, h, "/a") != spec.No {
		t.Error("a refused write set its key")
	}
	if _, err := os.Stat(lock); err != nil {
		t.Errorf("skein removed a live holder's lock: %v", err)
	}
}
