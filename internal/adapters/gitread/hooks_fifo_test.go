package gitread

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/filestest"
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
	hooks := filepath.Join(dir, ".git", "hooks")
	filestest.Pipe(t, filepath.Join(hooks, "pre-commit"), 0o755)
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
		if root, err := os.OpenRoot(hooks); err == nil {
			if f, err := confine.OpenNoWait(root, "pre-commit", os.O_WRONLY, 0); err == nil {
				_ = f.Close()
			}
			_ = root.Close()
		}
		t.Fatal("ReadHooks waited on a FIFO")
	}
}
