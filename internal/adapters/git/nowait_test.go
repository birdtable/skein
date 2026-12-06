//go:build unix

package git

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// #3547 (A-35): an ignored file that is a pipe is refused at once, never
// waited on, and the worktree is not given it; a link that stays inside the
// main clone is still followed and copied (#3439's rule).
//
// What it costs when this fails: a pipe a repository plants among its
// ignored files stops every start into it, or a repo's .env -> .env.local
// is dropped from every new worktree.
func TestACopyOfAPipeIsRefusedAtOnceAndAnInCloneLinkIsCopied(t *testing.T) {
	t.Parallel()
	clone, dir := includeFolders(t)
	if err := syscall.Mkfifo(filepath.Join(clone, ".env"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		got, err := (Writer{}).Include(context.Background(), clone, dir, []string{".env"})
		if len(got) != 0 {
			t.Errorf("a pipe was copied: %q", got)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe: no refusal")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the copy waited on a pipe")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".env")); err == nil {
		t.Error(".env exists in the worktree after a refused copy")
	}

	_ = os.MkdirAll(filepath.Join(clone, "secret"), 0o750)
	_ = os.WriteFile(filepath.Join(clone, "secret", "real"), []byte("X=1\n"), 0o600)
	if err := os.Symlink("real", filepath.Join(clone, "secret", "alias")); err != nil {
		t.Fatal(err)
	}
	got, err := (Writer{}).Include(context.Background(), clone, dir, []string{"secret/alias"})
	if err != nil || len(got) != 1 {
		t.Fatalf("an in-clone link: copied %q, %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "secret", "alias")); string(b) != "X=1\n" {
		t.Errorf("the in-clone link's copy holds %q", b)
	}
}
