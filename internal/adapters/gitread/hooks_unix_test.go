//go:build unix

package gitread

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A-03 (#3490): a FIFO at a hook's path made a plain open wait for a writer
// that never came, and the watch hung with it. The hook is said unreadable,
// and the call returns.
//
// What it costs when this fails: one planted file in .git/hooks stops the
// fleet's watch, which reads every worktree's hooks.
func TestAHookThatIsAFifoIsSaidUnreadableAndNeverBlocks(t *testing.T) {
	t.Parallel()
	dir := hookRepo(t)
	p := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := syscall.Mkfifo(p, 0o755); err != nil {
		t.Fatal(err)
	}
	type res struct {
		h   Hooks
		err error
	}
	done := make(chan res, 1)
	go func() {
		h, err := ReadHooks(context.Background(), "", dir)
		done <- res{h, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		fs := r.h.Findings(pathWith(t, "sh"))
		if len(fs) != 1 || fs[0].Kind != HookUnreadable || fs[0].Detail == "" {
			t.Errorf("findings %+v", fs)
		}
	case <-time.After(5 * time.Second):
		// Open the fifo for writing so the stuck reader ends with the test.
		if f, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = f.Close()
		}
		t.Fatal("ReadHooks waited on a FIFO")
	}
}
